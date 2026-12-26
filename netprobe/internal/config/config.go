// Package config carrega e valida a configuração de alvos do netprobe.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// Tipos de sondagem suportados.
const (
	TypeHTTP = "http"
	TypeTCP  = "tcp"
	TypeDNS  = "dns"
	TypeTLS  = "tls"
)

// Valores padrão aplicados quando o campo é omitido.
const (
	DefaultInterval         = 60 * time.Second
	DefaultTimeout          = 5 * time.Second
	DefaultFailureThreshold = 3
	DefaultExpectStatus     = 200
	DefaultDatabase         = "netprobe.db"
	MinInterval             = 1 * time.Second
	MaxTimeout              = 60 * time.Second
)

// Duration é um time.Duration que aceita strings como "30s" ou "5m" no JSON.
type Duration struct {
	time.Duration
}

// UnmarshalJSON lê uma string de duração (ex.: "800ms") ou um número em nanossegundos.
func (d *Duration) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		if s == "" {
			d.Duration = 0
			return nil
		}
		parsed, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf("duração inválida %q: %w", s, err)
		}
		d.Duration = parsed
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("duração deve ser string ou número: %w", err)
	}
	d.Duration = time.Duration(n)
	return nil
}

// MarshalJSON escreve a duração como string legível.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(d.Duration.String())
}

// Target descreve um alvo a ser monitorado.
type Target struct {
	Name             string   `json:"name"`
	Type             string   `json:"type"`
	Target           string   `json:"target"`
	Interval         Duration `json:"interval"`
	Timeout          Duration `json:"timeout"`
	FailureThreshold int      `json:"failure_threshold"`
	DegradedLatency  Duration `json:"degraded_latency"`
	ExpectStatus     int      `json:"expect_status"`
	CertWarnDays     []int    `json:"cert_warn_days"`
}

// Config é a configuração raiz do arquivo de alvos.
type Config struct {
	Database string `json:"database"`
	Webhook  string `json:"webhook"`
	// Queue é a URL do gopulse-jobs: com ela, o webhook vira um job com retry e DLQ.
	Queue string `json:"queue"`
	// MiniDB é um arquivo do minidb que recebe uma cópia de cada sondagem.
	MiniDB  string   `json:"minidb"`
	Targets []Target `json:"targets"`
}

// Load lê, aplica padrões e valida o arquivo JSON indicado.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("lendo configuração: %w", err)
	}
	return Parse(data)
}

// Parse decodifica bytes JSON, aplica padrões e valida.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decodificando JSON: %w", err)
	}
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) applyDefaults() {
	if c.Database == "" {
		c.Database = DefaultDatabase
	}
	for i := range c.Targets {
		t := &c.Targets[i]
		if t.Interval.Duration == 0 {
			t.Interval.Duration = DefaultInterval
		}
		if t.Timeout.Duration == 0 {
			t.Timeout.Duration = DefaultTimeout
		}
		if t.FailureThreshold == 0 {
			t.FailureThreshold = DefaultFailureThreshold
		}
		if t.Type == TypeHTTP && t.ExpectStatus == 0 {
			t.ExpectStatus = DefaultExpectStatus
		}
		if len(t.CertWarnDays) == 0 && (t.Type == TypeHTTP || t.Type == TypeTLS) {
			t.CertWarnDays = []int{30, 15, 7}
		}
		sort.Sort(sort.Reverse(sort.IntSlice(t.CertWarnDays)))
	}
}

// Validate verifica a consistência de todos os campos.
func (c *Config) Validate() error {
	var errs []error
	if c.Queue != "" {
		if u, err := url.Parse(c.Queue); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("queue deve ser a URL http(s) do gopulse-jobs"))
		}
		if c.Webhook == "" {
			errs = append(errs, errors.New("queue exige webhook"))
		}
	}
	if len(c.Targets) == 0 {
		errs = append(errs, errors.New("nenhum alvo configurado"))
	}
	seen := make(map[string]bool, len(c.Targets))
	for i := range c.Targets {
		t := &c.Targets[i]
		prefix := fmt.Sprintf("targets[%d] (%q)", i, t.Name)
		if strings.TrimSpace(t.Name) == "" {
			errs = append(errs, fmt.Errorf("targets[%d]: name é obrigatório", i))
		} else if seen[t.Name] {
			errs = append(errs, fmt.Errorf("%s: name duplicado", prefix))
		}
		seen[t.Name] = true

		switch t.Type {
		case TypeHTTP, TypeTCP, TypeDNS, TypeTLS:
		default:
			errs = append(errs, fmt.Errorf("%s: type deve ser http, tcp, dns ou tls", prefix))
		}
		if strings.TrimSpace(t.Target) == "" {
			errs = append(errs, fmt.Errorf("%s: target é obrigatório", prefix))
		}
		if t.Type == TypeHTTP && !strings.HasPrefix(t.Target, "http://") && !strings.HasPrefix(t.Target, "https://") {
			errs = append(errs, fmt.Errorf("%s: target HTTP deve começar com http:// ou https://", prefix))
		}
		if (t.Type == TypeTCP || t.Type == TypeTLS) && !strings.Contains(t.Target, ":") {
			errs = append(errs, fmt.Errorf("%s: target deve estar no formato host:porta", prefix))
		}
		if t.Interval.Duration < MinInterval {
			errs = append(errs, fmt.Errorf("%s: interval mínimo é %s", prefix, MinInterval))
		}
		if t.Timeout.Duration <= 0 || t.Timeout.Duration > MaxTimeout {
			errs = append(errs, fmt.Errorf("%s: timeout deve estar entre 1ns e %s", prefix, MaxTimeout))
		}
		if t.Timeout.Duration >= t.Interval.Duration {
			errs = append(errs, fmt.Errorf("%s: timeout deve ser menor que interval", prefix))
		}
		if t.FailureThreshold < 1 {
			errs = append(errs, fmt.Errorf("%s: failure_threshold deve ser >= 1", prefix))
		}
		if t.DegradedLatency.Duration < 0 {
			errs = append(errs, fmt.Errorf("%s: degraded_latency não pode ser negativo", prefix))
		}
		if t.Type == TypeHTTP && (t.ExpectStatus < 100 || t.ExpectStatus > 599) {
			errs = append(errs, fmt.Errorf("%s: expect_status inválido", prefix))
		}
		for _, d := range t.CertWarnDays {
			if d <= 0 {
				errs = append(errs, fmt.Errorf("%s: cert_warn_days deve conter apenas valores positivos", prefix))
				break
			}
		}
	}
	return errors.Join(errs...)
}

// Find retorna o alvo com o nome indicado, ou nil.
func (c *Config) Find(name string) *Target {
	for i := range c.Targets {
		if c.Targets[i].Name == name {
			return &c.Targets[i]
		}
	}
	return nil
}

// AdHoc monta um alvo avulso e escolhe o tipo de sondagem pelo formato do alvo.
func AdHoc(s string, timeout time.Duration, expect int) (Target, error) {
	if timeout <= 0 {
		return Target{}, errors.New("--timeout deve ser maior que zero")
	}
	t := Target{
		Name:         s,
		Target:       s,
		Timeout:      Duration{Duration: timeout},
		ExpectStatus: expect,
	}
	switch {
	case strings.HasPrefix(s, "http://"), strings.HasPrefix(s, "https://"):
		t.Type = TypeHTTP
	case strings.Contains(s, ":"):
		t.Type = TypeTCP
	default:
		return t, fmt.Errorf("alvo %q deve ser uma URL http(s) ou host:porta", s)
	}
	return t, nil
}
