package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/api"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/domain"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/metrics"
	"github.com/AdamGabriel1/go-web-services/gopulse-jobs/internal/store"
)

func newAPI(t *testing.T) (*httptest.Server, *store.Store, *api.Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := api.NewServer(api.Options{
		Store:             st,
		Notify:            func() {},
		IsKnown:           func(typ string) bool { return typ == "sleep_demo" || typ == "fail_demo" },
		Metrics:           &metrics.Metrics{},
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		DefaultMaxRetries: 3,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, st, srv
}

func call(t *testing.T, method, url, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestCreateAndGetJob(t *testing.T) {
	ts, _, _ := newAPI(t)
	code, out := call(t, "POST", ts.URL+"/api/v1/jobs",
		`{"type":"sleep_demo","payload":{"duration":"1ms"},"maxRetries":2}`)
	if code != http.StatusCreated {
		t.Fatalf("esperava 201, veio %d: %v", code, out)
	}
	id := out["id"].(string)
	code, out = call(t, "GET", ts.URL+"/api/v1/jobs/"+id, "")
	if code != 200 || out["status"] != "pending" || out["maxRetries"].(float64) != 2 {
		t.Fatalf("GET inesperado: %d %v", code, out)
	}
}

func TestIdempotentCreateReturnsSameJob(t *testing.T) {
	ts, _, _ := newAPI(t)
	body := `{"type":"sleep_demo","idempotencyKey":"abc"}`
	c1, o1 := call(t, "POST", ts.URL+"/api/v1/jobs", body)
	c2, o2 := call(t, "POST", ts.URL+"/api/v1/jobs", body)
	if c1 != 201 || c2 != 200 || o1["id"] != o2["id"] {
		t.Fatalf("idempotência falhou: %d/%d %v %v", c1, c2, o1["id"], o2["id"])
	}
}

func TestValidation(t *testing.T) {
	ts, _, _ := newAPI(t)
	cases := []struct {
		name, body string
		want       int
	}{
		{"json inválido", `{"type":`, 400},
		{"campo desconhecido", `{"type":"sleep_demo","x":1}`, 400},
		{"tipo sem handler", `{"type":"nope"}`, 422},
		{"maxRetries fora do limite", `{"type":"sleep_demo","maxRetries":99}`, 422},
	}
	for _, c := range cases {
		if code, _ := call(t, "POST", ts.URL+"/api/v1/jobs", c.body); code != c.want {
			t.Errorf("%s: esperava %d, veio %d", c.name, c.want, code)
		}
	}
}

func TestRetryDeadAndCancel(t *testing.T) {
	ts, st, _ := newAPI(t)
	ctx := context.Background()
	now := time.Now().UTC()
	j, _, err := st.Enqueue(ctx, domain.Job{
		ID: domain.NewID(), Type: "fail_demo", Payload: []byte(`{}`), Status: domain.StatusPending,
		MaxRetries: 0, RunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	claimed, att, _, _ := st.Claim(ctx, now, time.Minute)
	st.RecordFailure(ctx, claimed.ID, att, "erro", now, true, now)

	if code, out := call(t, "POST", ts.URL+"/api/v1/jobs/"+j.ID+"/retry", ""); code != 200 || out["status"] != "pending" {
		t.Fatalf("retry da DLQ falhou: %d %v", code, out)
	}
	if code, out := call(t, "DELETE", ts.URL+"/api/v1/jobs/"+j.ID, ""); code != 200 || out["status"] != "cancelled" {
		t.Fatalf("cancel falhou: %d %v", code, out)
	}
	if code, _ := call(t, "DELETE", ts.URL+"/api/v1/jobs/"+j.ID, ""); code != 409 {
		t.Fatalf("cancel repetido deveria ser 409, veio %d", code)
	}
	if code, _ := call(t, "GET", ts.URL+"/api/v1/jobs/inexistente", ""); code != 404 {
		t.Fatalf("esperava 404, veio %d", code)
	}
}

func TestListFilterByType(t *testing.T) {
	ts, _, _ := newAPI(t)
	call(t, "POST", ts.URL+"/api/v1/jobs", `{"type":"sleep_demo"}`)
	call(t, "POST", ts.URL+"/api/v1/jobs", `{"type":"fail_demo"}`)
	_, out := call(t, "GET", ts.URL+"/api/v1/jobs?type=fail_demo&limit=10", "")
	items := out["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("filtro por tipo deveria retornar 1 item, veio %d", len(items))
	}
}

func TestDrainingRejectsNewJobs(t *testing.T) {
	ts, _, srv := newAPI(t)
	srv.SetDraining(true)
	if code, _ := call(t, "POST", ts.URL+"/api/v1/jobs", `{"type":"sleep_demo"}`); code != 503 {
		t.Fatalf("durante shutdown esperava 503, veio %d", code)
	}
	if code, _ := call(t, "GET", ts.URL+"/healthz", ""); code != 503 {
		t.Fatalf("healthz durante shutdown esperava 503, veio %d", code)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	ts, _, _ := newAPI(t)
	call(t, "POST", ts.URL+"/api/v1/jobs", `{"type":"sleep_demo"}`)
	resp, err := http.Get(ts.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `gopulse_jobs_by_status{status="pending"} 1`) {
		t.Fatalf("métricas sem o job pendente:\n%s", body)
	}
}

func TestServesUI(t *testing.T) {
	ts, _, _ := newAPI(t)
	for path, want := range map[string]int{"/": 200, "/app.js": 200, "/base.css": 200, "/nada": 404} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: esperava %d, veio %d", path, want, resp.StatusCode)
		}
	}
}
