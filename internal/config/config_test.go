package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseExampleFile(t *testing.T) {
	data, err := os.ReadFile("../../targets.example.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse do exemplo: %v", err)
	}
	if len(cfg.Targets) != 4 {
		t.Fatalf("alvos = %d, quer 4", len(cfg.Targets))
	}
	if cfg.Find("api-banco") == nil {
		t.Fatal("api-banco não encontrado")
	}
}

func TestDefaultsApplied(t *testing.T) {
	cfg, err := Parse([]byte(`{"targets":[{"name":"a","type":"http","target":"https://exemplo.com"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database != DefaultDatabase {
		t.Errorf("Database = %q", cfg.Database)
	}
	tg := cfg.Targets[0]
	if tg.Interval.Duration != DefaultInterval {
		t.Errorf("Interval = %v", tg.Interval.Duration)
	}
	if tg.Timeout.Duration != DefaultTimeout {
		t.Errorf("Timeout = %v", tg.Timeout.Duration)
	}
	if tg.FailureThreshold != DefaultFailureThreshold {
		t.Errorf("FailureThreshold = %d", tg.FailureThreshold)
	}
	if tg.ExpectStatus != DefaultExpectStatus {
		t.Errorf("ExpectStatus = %d", tg.ExpectStatus)
	}
	want := []int{30, 15, 7}
	if len(tg.CertWarnDays) != 3 || tg.CertWarnDays[0] != want[0] || tg.CertWarnDays[2] != want[2] {
		t.Errorf("CertWarnDays = %v", tg.CertWarnDays)
	}
}

func TestDurationAcceptsStringAndNumber(t *testing.T) {
	cfg, err := Parse([]byte(`{"targets":[{"name":"a","type":"tcp","target":"h:1","interval":"2m","timeout":3000000000}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Targets[0].Interval.Duration != 2*time.Minute {
		t.Errorf("Interval = %v", cfg.Targets[0].Interval.Duration)
	}
	if cfg.Targets[0].Timeout.Duration != 3*time.Second {
		t.Errorf("Timeout = %v", cfg.Targets[0].Timeout.Duration)
	}
}

func TestValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		targets string
		want    string
	}{
		{"nenhum alvo", ``, "nenhum alvo"},
		{"tipo inválido", `{"name":"a","type":"ftp","target":"h:1"}`, "type deve ser"},
		{"timeout >= interval", `{"name":"a","type":"tcp","target":"h:1","interval":"5s","timeout":"5s"}`, "timeout deve ser menor"},
		{"nome duplicado", `{"name":"a","type":"tcp","target":"h:1"},{"name":"a","type":"tcp","target":"h:2"}`, "name duplicado"},
		{"http sem esquema", `{"name":"a","type":"http","target":"exemplo.com"}`, "http:// ou https://"},
		{"tcp sem porta", `{"name":"a","type":"tcp","target":"exemplo.com"}`, "host:porta"},
		{"campo desconhecido", `{"name":"a","type":"tcp","target":"h:1","intervl":"1m"}`, "unknown field"},
		{"intervalo muito curto", `{"name":"a","type":"tcp","target":"h:1","interval":"500ms","timeout":"100ms"}`, "interval mínimo"},
		{"duração inválida", `{"name":"a","type":"tcp","target":"h:1","interval":"abc"}`, "duração inválida"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			body := `{"targets":[` + c.targets + `]}`
			_, err := Parse([]byte(body))
			if err == nil {
				t.Fatalf("esperava erro contendo %q", c.want)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("erro = %v, quer conter %q", err, c.want)
			}
		})
	}
}
