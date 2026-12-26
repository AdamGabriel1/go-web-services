package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestAuth(t *testing.T) {
	a, err := NewAuth(AuthConfig{Password: "senha-bem-longa", APIKey: strings.Repeat("k", 24), KeyHeader: "X-API-Key", TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	var seen *http.Request
	h := a.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { seen = r }))
	send := func(method, target, body string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, target, strings.NewReader(body))
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		seen = nil
		h.ServeHTTP(w, r)
		return w
	}
	form := map[string]string{"Content-Type": "application/x-www-form-urlencoded"}

	if w := send("GET", "/api", "", nil); w.Code != 401 || seen != nil {
		t.Fatalf("sem credencial: %d", w.Code)
	}
	if w := send("GET", "/x?a=1", "", map[string]string{"Accept": "text/html"}); w.Header().Get("Location") != "/_login?next="+url.QueryEscape("/x?a=1") {
		t.Fatalf("redirecionamento: %q", w.Header().Get("Location"))
	}
	if w := send("POST", "/_login", "password=errada", form); w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("senha errada: %d", w.Code)
	}
	w := send("POST", "/_login", "password=senha-bem-longa&next=//evil.test", form)
	if w.Code != 303 || w.Header().Get("Location") != "/" {
		t.Fatalf("login: %d %q", w.Code, w.Header().Get("Location"))
	}
	c := w.Result().Cookies()[0]
	session := c.Name + "=" + c.Value
	if send("GET", "/api", "", map[string]string{"Cookie": session + "; app=1"}); seen == nil || seen.Header.Get("Cookie") != "app=1" {
		t.Fatal("sessão válida deveria passar, sem vazar o cookie do gateway")
	}
	if send("GET", "/api", "", map[string]string{"Cookie": session + "0"}); seen != nil {
		t.Fatal("cookie adulterado passou")
	}
	if w := send("POST", "/api", "", map[string]string{"Cookie": session, "Origin": "http://localhost:9999"}); w.Code != 403 || seen != nil {
		t.Fatalf("CSRF de outra porta: %d", w.Code)
	}
	if send("GET", "/app.js", "", map[string]string{"Cookie": session, "Origin": "http://example.com"}); seen == nil || seen.Header.Get("Origin") != "" {
		t.Fatal("a origem do próprio gateway deveria passar e ser removida")
	}
	if send("GET", "/api", "", map[string]string{"X-API-Key": strings.Repeat("k", 24)}); seen == nil || seen.Header.Get("X-API-Key") != "" {
		t.Fatal("chave de API deveria passar e ser removida")
	}
	a.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if send("GET", "/api", "", map[string]string{"Cookie": session}); seen != nil {
		t.Fatal("sessão expirada passou")
	}
	code := 0
	for i := 0; i < 6; i++ {
		code = send("POST", "/_login", "password=x", form).Code
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("força bruta: %d", code)
	}
}
