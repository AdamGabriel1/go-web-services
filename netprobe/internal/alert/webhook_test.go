package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQueueThenDirectFallback(t *testing.T) {
	direct := 0
	hook := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { direct++ }))
	defer hook.Close()
	var job struct {
		Type    string
		Payload struct {
			URL  string
			Body Event
		}
	}
	status := http.StatusCreated
	queue := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&job)
		w.WriteHeader(status)
	}))
	defer queue.Close()

	n := NewNotifier(hook.URL)
	n.Queue = queue.URL + "/"
	if err := n.Send(context.Background(), Event{Target: "site", Event: EventDown}); err != nil {
		t.Fatal(err)
	}
	if direct != 0 || job.Type != "http_webhook" || job.Payload.URL != hook.URL || job.Payload.Body.Target != "site" {
		t.Fatalf("deveria ir só para a fila: %d %+v", direct, job)
	}
	status = http.StatusServiceUnavailable
	if err := n.Send(context.Background(), Event{Target: "site"}); err != nil || direct != 1 {
		t.Fatalf("fila fora do ar deveria cair no envio direto: %v, %d", err, direct)
	}
}
