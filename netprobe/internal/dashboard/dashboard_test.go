package dashboard

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/alert"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/config"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
	"github.com/AdamGabriel1/go-web-services/netprobe/internal/store"
)

func setup(t *testing.T, local bool) http.Handler {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg, err := config.Parse([]byte(`{"targets":[{"name":"site","type":"http","target":"http://u:senha@x.test"},{"name":"novo","type":"dns","target":"x.test"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	live := NewLive()
	for i, ok := range []bool{true, true, false} {
		r := probe.Result{Target: "site", Type: "http", CheckedAt: time.Now().Add(-time.Duration(3-i) * time.Second), OK: ok, TotalMs: 10}
		if err := st.SaveResult(r); err != nil {
			t.Fatal(err)
		}
		live.Set(r, alert.Up)
	}
	return Handler(cfg, st, live, local)
}

func call(h http.Handler, method, target, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = "127.0.0.1:8090"
	if edit != nil {
		edit(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestTargetsHidePasswordAndShowState(t *testing.T) {
	w := call(setup(t, true), "GET", "/api/targets", "", nil)
	if strings.Contains(w.Body.String(), "senha") {
		t.Fatal("senha do alvo exposta")
	}
	var out struct{ Targets []targetView }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Targets) != 2 || out.Targets[0].State != alert.Up || out.Targets[1].State != "" {
		t.Fatalf("alvos inesperados: %+v", out.Targets)
	}
}

func TestSeriesCountsEveryCheck(t *testing.T) {
	h := setup(t, true)
	var out struct{ Points []store.Bucket }
	if err := json.Unmarshal(call(h, "GET", "/api/series?target=site&since=1h", "", nil).Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	checks, up := 0, 0
	for _, p := range out.Points {
		checks, up = checks+p.Checks, up+p.Up
	}
	if checks != 3 || up != 2 {
		t.Fatalf("esperava 3 sondagens e 2 sucessos, veio %d/%d", checks, up)
	}
	if c := call(h, "GET", "/api/series?target=site&since=x", "", nil).Code; c != 422 {
		t.Fatalf("since inválido: %d", c)
	}
}

func TestProtection(t *testing.T) {
	local, exposed := setup(t, true), setup(t, false)
	if c := call(local, "GET", "/api/targets", "", func(r *http.Request) { r.Host = "evil.test" }).Code; c != 403 {
		t.Errorf("DNS rebinding: %d", c)
	}
	if c := call(local, "POST", "/api/check", "{}", func(r *http.Request) { r.Header.Set("Origin", "https://evil.test") }).Code; c != 403 {
		t.Errorf("CSRF: %d", c)
	}
	if c := call(exposed, "POST", "/api/check", `{"target":"127.0.0.1:1"}`, nil).Code; c != 403 {
		t.Errorf("sondagem avulsa em painel exposto: %d", c)
	}
	if c := call(local, "GET", "/", "", nil).Code; c != 200 {
		t.Errorf("interface: %d", c)
	}
}
