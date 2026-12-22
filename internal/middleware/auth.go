package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const sessionCookie = "edgegate_session"

type AuthConfig struct {
	Password  string
	APIKey    string // vazio desliga o acesso por chave
	KeyHeader string
	TTL       time.Duration
	Secure    bool
}

// Auth exige login antes de qualquer rota. Cookies não distinguem porta, então
// uma sessão vale para todos os serviços publicados no mesmo host.
type Auth struct {
	cfg    AuthConfig
	key    []byte // sorteada na partida: reiniciar o gateway encerra as sessões
	logins *RateLimiter
	now    func() time.Time
}

func NewAuth(cfg AuthConfig) (*Auth, error) {
	if len(cfg.Password) < 12 {
		return nil, errors.New("a senha do gateway precisa ter ao menos 12 caracteres")
	}
	if cfg.APIKey != "" && len(cfg.APIKey) < 24 {
		return nil, errors.New("a chave de API do gateway precisa ter ao menos 24 caracteres")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return &Auth{
		cfg: cfg, key: key, now: time.Now,
		// 5 tentativas seguidas por IP, depois uma a cada 5 s.
		logins: NewRateLimiter(RateLimitConfig{Enabled: true, RPS: 0.2, Burst: 5, IdleTTL: 10 * time.Minute}),
	}, nil
}

// Run descarta periodicamente os contadores de login ociosos.
func (a *Auth) Run(ctx context.Context) { a.logins.Run(ctx, time.Minute) }

func (a *Auth) Middleware(next http.Handler) http.Handler {
	login := a.logins.Middleware(http.HandlerFunc(a.login))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Outros serviços em localhost são "same-site" para o cookie: só a origem os distingue.
		if o := r.Header.Get("Origin"); o != "" {
			if u, err := url.Parse(o); err == nil && u.Host == r.Host {
				// Já conferida aqui; o upstream vê outro Host e a recusaria. Vale também
				// para GET: o navegador envia Origin ao carregar módulos JS.
				r.Header.Del("Origin")
			} else if r.Method != http.MethodGet && r.Method != http.MethodHead {
				authError(w, http.StatusForbidden, "origem não permitida")
				return
			}
		}
		switch {
		case r.URL.Path == "/_health", r.URL.Path == "/_ui/base.css", r.URL.Path == "/_ui/app.css":
			next.ServeHTTP(w, r)
			return
		case r.URL.Path == "/_login" && r.Method == http.MethodPost:
			login.ServeHTTP(w, r)
			return
		case r.URL.Path == "/_login":
			a.page(w, http.StatusOK, safeNext(r.URL.Query().Get("next")), "")
			return
		case r.URL.Path == "/_logout" && r.Method == http.MethodPost:
			a.setCookie(w, "", -1)
			http.Redirect(w, r, "/_login", http.StatusSeeOther)
			return
		}
		if !a.allowed(r) {
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodGet && strings.Contains(r.Header.Get("Accept"), "text/html") {
				http.Redirect(w, r, "/_login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
				return
			}
			authError(w, http.StatusUnauthorized, "faça login no gateway: recarregue a página")
			return
		}
		a.strip(r)
		next.ServeHTTP(w, r)
	})
}

func (a *Auth) allowed(r *http.Request) bool {
	if k := r.Header.Get(a.cfg.KeyHeader); a.cfg.APIKey != "" && k != "" {
		return same(k, a.cfg.APIKey)
	}
	c, err := r.Cookie(sessionCookie)
	return err == nil && a.valid(c.Value)
}

// strip impede que a credencial do gateway chegue aos upstreams.
func (a *Auth) strip(r *http.Request) {
	if a.cfg.APIKey != "" {
		r.Header.Del(a.cfg.KeyHeader)
	}
	cookies := r.Cookies()
	r.Header.Del("Cookie")
	for _, c := range cookies {
		if c.Name != sessionCookie {
			r.AddCookie(c)
		}
	}
}

func (a *Auth) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	next := safeNext(r.PostFormValue("next"))
	if !same(r.PostFormValue("password"), a.cfg.Password) {
		a.page(w, http.StatusUnauthorized, next, "Senha incorreta.")
		return
	}
	exp := strconv.FormatInt(a.now().Add(a.cfg.TTL).Unix(), 10)
	a.setCookie(w, exp+"."+a.sign(exp), int(a.cfg.TTL.Seconds()))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (a *Auth) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.cfg.Secure, SameSite: http.SameSiteLaxMode,
	})
}

func (a *Auth) sign(s string) string {
	m := hmac.New(sha256.New, a.key)
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil))
}

func (a *Auth) valid(token string) bool {
	exp, sig, ok := strings.Cut(token, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(a.sign(exp))) {
		return false
	}
	t, err := strconv.ParseInt(exp, 10, 64)
	return err == nil && a.now().Unix() < t
}

func same(x, y string) bool {
	a, b := sha256.Sum256([]byte(x)), sha256.Sum256([]byte(y))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// safeNext só aceita caminhos deste host, para o login não virar redirecionador aberto.
func safeNext(s string) string {
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\\r\n\t") {
		return "/"
	}
	return s
}

func authError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

var loginPage = template.Must(template.New("login").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Entrar</title><link rel="icon" href="data:,"><link rel="stylesheet" href="/_ui/base.css"><link rel="stylesheet" href="/_ui/app.css"></head>
<body><header class="top"><h1>edgegate</h1></header>
<main class="login"><h2>Entrar</h2>{{if .Error}}<div class="note bad" role="alert">{{.Error}}</div>{{end}}
<form class="stack" method="post" action="/_login"><input type="hidden" name="next" value="{{.Next}}">
<label>Senha<input type="password" name="password" autocomplete="current-password" required autofocus></label>
<div><button class="go">Entrar</button></div></form></main></body></html>`))

func (a *Auth) page(w http.ResponseWriter, status int, next, msg string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	w.WriteHeader(status)
	_ = loginPage.Execute(w, struct{ Next, Error string }{next, msg})
}
