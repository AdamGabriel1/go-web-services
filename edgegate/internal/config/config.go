package config

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Duration aceita strings como "5s" no JSON.
type Duration time.Duration

func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("duração deve ser string (ex.: \"5s\"): %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duração inválida %q: %w", s, err)
	}
	*d = Duration(v)
	return nil
}

func (d Duration) D() time.Duration { return time.Duration(d) }

type Config struct {
	Listen    string    `json:"listen"`
	Timeouts  Timeouts  `json:"timeouts"`
	RateLimit RateLimit `json:"rate_limit"`
	Health    Health    `json:"health"`
	Auth      Auth      `json:"auth"`
	// MonitorURL é o painel do netprobe, consultado pela tela Serviços.
	MonitorURL string  `json:"monitor_url"`
	Routes     []Route `json:"routes"`
}

// Auth liga o login do gateway. Os segredos vêm do ambiente, nunca do arquivo.
type Auth struct {
	Enabled      bool     `json:"enabled"`
	PasswordEnv  string   `json:"password_env"`
	APIKeyEnv    string   `json:"api_key_env"`
	SessionTTL   Duration `json:"session_ttl"`
	SecureCookie bool     `json:"secure_cookie"`
}

type Timeouts struct {
	ReadHeader Duration `json:"read_header"`
	Idle       Duration `json:"idle"`
	Upstream   Duration `json:"upstream"`
	Shutdown   Duration `json:"shutdown"`
}

type RateLimit struct {
	Enabled      bool     `json:"enabled"`
	RPS          float64  `json:"rps"`
	Burst        int      `json:"burst"`
	APIKeyHeader string   `json:"api_key_header"`
	IdleTTL      Duration `json:"idle_ttl"`
}

type Health struct {
	Path     string   `json:"path"`
	Interval Duration `json:"interval"`
	Timeout  Duration `json:"timeout"`
}

type Route struct {
	Name       string   `json:"name"`
	PathPrefix string   `json:"path_prefix"`
	Listen     string   `json:"listen"` // endereço próprio da rota; vazio usa o principal
	Strategy   string   `json:"strategy"`
	Upstreams  []string `json:"upstreams"`
	Breaker    Breaker  `json:"circuit_breaker"`
}

type Breaker struct {
	FailureThreshold int      `json:"failure_threshold"`
	Cooldown         Duration `json:"cooldown"`
}

// Port devolve a porta própria da rota, ou "" quando ela usa o endereço principal.
func (r Route) Port() string {
	_, port, _ := net.SplitHostPort(r.Listen)
	return port
}

// Parse decodifica, aplica padrões e valida. Campos desconhecidos são erro.
func Parse(data []byte) (*Config, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("json inválido: %w", err)
	}
	c.applyDefaults()
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("lendo %s: %w", path, err)
	}
	return Parse(data)
}

func (c *Config) applyDefaults() {
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.Timeouts.ReadHeader == 0 {
		c.Timeouts.ReadHeader = Duration(5 * time.Second)
	}
	if c.Timeouts.Idle == 0 {
		c.Timeouts.Idle = Duration(60 * time.Second)
	}
	if c.Timeouts.Upstream == 0 {
		c.Timeouts.Upstream = Duration(10 * time.Second)
	}
	if c.Timeouts.Shutdown == 0 {
		c.Timeouts.Shutdown = Duration(15 * time.Second)
	}
	if c.RateLimit.Burst == 0 {
		c.RateLimit.Burst = 10
	}
	if c.RateLimit.APIKeyHeader == "" {
		c.RateLimit.APIKeyHeader = "X-API-Key"
	}
	if c.RateLimit.IdleTTL == 0 {
		c.RateLimit.IdleTTL = Duration(10 * time.Minute)
	}
	if c.Auth.PasswordEnv == "" {
		c.Auth.PasswordEnv = "EDGEGATE_PASSWORD"
	}
	if c.Auth.APIKeyEnv == "" {
		c.Auth.APIKeyEnv = "EDGEGATE_API_KEY"
	}
	if c.Auth.SessionTTL == 0 {
		c.Auth.SessionTTL = Duration(12 * time.Hour)
	}
	if c.Health.Path == "" {
		c.Health.Path = "/healthz"
	}
	if c.Health.Interval == 0 {
		c.Health.Interval = Duration(5 * time.Second)
	}
	if c.Health.Timeout == 0 {
		c.Health.Timeout = Duration(time.Second)
	}
	for i := range c.Routes {
		r := &c.Routes[i]
		if r.Strategy == "" {
			r.Strategy = "round_robin"
		}
		if r.Breaker.FailureThreshold == 0 {
			r.Breaker.FailureThreshold = 5
		}
		if r.Breaker.Cooldown == 0 {
			r.Breaker.Cooldown = Duration(30 * time.Second)
		}
	}
}

func (c *Config) Validate() error {
	var errs []error
	bad := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	durations := []struct {
		name string
		d    Duration
	}{
		{"timeouts.read_header", c.Timeouts.ReadHeader},
		{"timeouts.idle", c.Timeouts.Idle},
		{"timeouts.upstream", c.Timeouts.Upstream},
		{"timeouts.shutdown", c.Timeouts.Shutdown},
		{"rate_limit.idle_ttl", c.RateLimit.IdleTTL},
		{"auth.session_ttl", c.Auth.SessionTTL},
		{"health.interval", c.Health.Interval},
		{"health.timeout", c.Health.Timeout},
	}
	for _, d := range durations {
		if d.d <= 0 {
			bad("%s deve ser maior que zero", d.name)
		}
	}
	if c.RateLimit.Enabled {
		if c.RateLimit.RPS <= 0 {
			bad("rate_limit.rps deve ser maior que zero")
		}
		if c.RateLimit.Burst < 1 {
			bad("rate_limit.burst deve ser >= 1")
		}
	}
	if !strings.HasPrefix(c.Health.Path, "/") {
		bad("health.path deve começar com /")
	}
	if c.MonitorURL != "" {
		if u, err := url.Parse(c.MonitorURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			bad("monitor_url inválida")
		}
	}
	if len(c.Routes) == 0 {
		bad("é obrigatória ao menos uma rota")
	}

	names := make(map[string]bool)
	prefixes := make(map[string]bool)
	for i, r := range c.Routes {
		where := fmt.Sprintf("routes[%d]", i)
		if r.Name == "" {
			bad("%s: name é obrigatório", where)
		} else if names[r.Name] {
			bad("%s: name %q duplicado", where, r.Name)
		}
		names[r.Name] = true

		switch {
		case !strings.HasPrefix(r.PathPrefix, "/"):
			bad("%s: path_prefix deve começar com /", where)
		case strings.HasPrefix(r.PathPrefix, "/_"):
			bad("%s: prefixo /_ é reservado aos endpoints internos", where)
		case prefixes[r.Port()+r.PathPrefix]:
			bad("%s: path_prefix %q duplicado", where, r.PathPrefix)
		}
		prefixes[r.Port()+r.PathPrefix] = true
		if r.Listen != "" {
			_, main, _ := net.SplitHostPort(c.Listen)
			if n, err := strconv.Atoi(r.Port()); err != nil || n < 1 || n > 65535 || r.Port() == main {
				bad("%s: listen deve ser host:porta, com porta diferente da principal", where)
			}
		}

		if r.Strategy != "round_robin" && r.Strategy != "least_connections" {
			bad("%s: estratégia %q desconhecida", where, r.Strategy)
		}
		if len(r.Upstreams) == 0 {
			bad("%s: upstreams é obrigatório", where)
		}
		seen := make(map[string]bool)
		for _, raw := range r.Upstreams {
			u, err := url.Parse(raw)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				bad("%s: upstream inválido %q (use http:// ou https://)", where, raw)
				continue
			}
			if seen[u.String()] {
				bad("%s: upstream %q duplicado", where, raw)
			}
			seen[u.String()] = true
		}
		if r.Breaker.FailureThreshold < 1 {
			bad("%s: failure_threshold deve ser >= 1", where)
		}
		if r.Breaker.Cooldown <= 0 {
			bad("%s: cooldown deve ser maior que zero", where)
		}
	}
	return errors.Join(errs...)
}

// Watch verifica o arquivo a cada interval e chama onChange quando o conteúdo muda.
// Configurações inválidas são registradas e ignoradas; a configuração em uso permanece.
func Watch(ctx context.Context, path string, interval time.Duration, log *slog.Logger, onChange func(*Config)) {
	initial, _ := os.ReadFile(path)
	last := sha256.Sum256(initial)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		data, err := os.ReadFile(path)
		if err != nil {
			log.Warn("falha ao ler configuração", "path", path, "err", err)
			continue
		}
		sum := sha256.Sum256(data)
		if sum == last {
			continue
		}
		last = sum
		cfg, err := Parse(data)
		if err != nil {
			log.Error("configuração inválida; mantendo a anterior", "err", err)
			continue
		}
		onChange(cfg)
	}
}
