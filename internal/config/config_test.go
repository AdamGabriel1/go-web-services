package config

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseAppliesDefaults(t *testing.T) {
	cfg, err := Parse([]byte(`{"routes":[{"name":"api","path_prefix":"/api/","upstreams":["http://127.0.0.1:9001"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":8080" || cfg.Routes[0].Strategy != "round_robin" || cfg.Routes[0].Breaker.FailureThreshold != 5 {
		t.Fatalf("padrões incorretos: %+v", cfg)
	}
	if cfg.Timeouts.Upstream.D() != 10*time.Second {
		t.Fatalf("timeout padrão incorreto: %v", cfg.Timeouts.Upstream.D())
	}
}

func TestParseRejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"campo desconhecido":   `{"routes":[],"foo":1}`,
		"sem rotas":            `{"routes":[]}`,
		"estratégia inválida":  `{"routes":[{"name":"a","path_prefix":"/a/","strategy":"random","upstreams":["http://x:1"]}]}`,
		"upstream sem esquema": `{"routes":[{"name":"a","path_prefix":"/a/","upstreams":["x:1"]}]}`,
		"prefixo reservado":    `{"routes":[{"name":"a","path_prefix":"/_x","upstreams":["http://x:1"]}]}`,
		"duração inválida":     `{"timeouts":{"upstream":"dez"},"routes":[{"name":"a","path_prefix":"/a/","upstreams":["http://x:1"]}]}`,
	}
	for name, raw := range cases {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("%s: esperava erro", name)
		}
	}
}

func TestWatchReloadsOnChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	write := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	valid := func(name string) string {
		return fmt.Sprintf(`{"routes":[{"name":%q,"path_prefix":"/api/","upstreams":["http://127.0.0.1:9001"]}]}`, name)
	}
	write(valid("v1"))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changed := make(chan *Config, 4)
	go Watch(ctx, path, 10*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)), func(c *Config) {
		changed <- c
	})
	time.Sleep(50 * time.Millisecond)

	write(valid("v2"))
	select {
	case c := <-changed:
		if c.Routes[0].Name != "v2" {
			t.Fatalf("esperado v2, veio %q", c.Routes[0].Name)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hot reload não disparou")
	}

	write(`{"routes":[`)
	select {
	case <-changed:
		t.Fatal("configuração inválida não deveria ser aplicada")
	case <-time.After(150 * time.Millisecond):
	}
}
