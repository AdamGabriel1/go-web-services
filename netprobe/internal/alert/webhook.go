package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Notifier envia eventos como JSON por POST. Sem URL configurada, não faz nada.
type Notifier struct {
	URL    string
	Queue  string // URL do gopulse-jobs; vazia = envio direto
	Client *http.Client
}

// NewNotifier cria um notificador com timeout de 10 s por envio.
func NewNotifier(url string) *Notifier {
	return &Notifier{URL: url, Client: &http.Client{Timeout: 10 * time.Second}}
}

// maxRetries com o backoff padrão do gopulse (até 5 min) cobre até cerca de 40 min fora do ar.
const maxRetries = 15

// Send entrega um evento. Com fila, ele vira um job http_webhook; se a fila não
// aceitar, o envio é direto, para um gopulse parado não silenciar os alertas.
func (n *Notifier) Send(ctx context.Context, ev Event) error {
	if n.URL == "" {
		return nil
	}
	if n.Queue != "" {
		err := n.post(ctx, strings.TrimRight(n.Queue, "/")+"/api/v1/jobs", map[string]any{
			"type":       "http_webhook",
			"maxRetries": maxRetries,
			"payload": map[string]any{
				"url": n.URL, "method": http.MethodPost, "body": ev,
				"headers": map[string]string{"User-Agent": "netprobe"},
			},
		})
		if err == nil {
			return nil
		}
		if direct := n.post(ctx, n.URL, ev); direct != nil {
			return errors.Join(fmt.Errorf("fila: %w", err), direct)
		}
		return nil
	}
	return n.post(ctx, n.URL, ev)
}

// post envia v como JSON. Qualquer status fora de 2xx é erro.
func (n *Notifier) post(ctx context.Context, url string, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("serializando evento: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("criando requisição do webhook: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "netprobe")

	resp, err := n.Client.Do(req)
	if err != nil {
		return fmt.Errorf("enviando webhook: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("webhook respondeu %d", resp.StatusCode)
	}
	return nil
}
