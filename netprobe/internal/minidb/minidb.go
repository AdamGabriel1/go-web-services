// Package minidb copia as sondagens para um banco do projeto minidb.
//
// O motor do minidb é interno ao módulo dele, então a cópia usa o executável
// (`minidb`, no PATH ou em $MINIDB_BIN), que confirma cada comando recebido.
package minidb

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
)

const schema = `CREATE TABLE checks (id INT PRIMARY KEY, target TEXT, checked_at INT, ok BOOL, total_ms FLOAT, error TEXT);
CREATE INDEX checks_target ON checks (target);
`

// Mirror mantém um processo minidb aberto. O valor nil não grava nada.
type Mirror struct {
	mu     sync.Mutex
	in     io.WriteCloser
	cmd    *exec.Cmd
	stderr bytes.Buffer
	lastID int64
	failed bool
}

// Open inicia o minidb e cria a tabela em um banco novo.
func Open(path string) (*Mirror, error) {
	bin := os.Getenv("MINIDB_BIN")
	if bin == "" {
		bin = "minidb"
	}
	// Uma execução curta confirma que o banco abre e diz se a tabela já existe.
	list := exec.Command(bin, path)
	list.Stdin = strings.NewReader(".tables\n")
	out, err := list.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			err = errors.New(strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("abrindo minidb %s: %w", path, err)
	}
	m := &Mirror{cmd: exec.Command(bin, path)}
	m.cmd.Stderr = &m.stderr
	if m.in, err = m.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if err := m.cmd.Start(); err != nil {
		return nil, err
	}
	hasTable := false
	for _, name := range strings.Fields(string(out)) {
		hasTable = hasTable || name == "checks"
	}
	if !hasTable {
		if _, err := io.WriteString(m.in, schema); err != nil {
			return nil, errors.Join(err, m.Close())
		}
	}
	return m, nil
}

// Save envia uma sondagem. Depois de uma falha, desiste: o SQLite continua
// sendo o histórico principal. Só a primeira falha é devolvida.
func (m *Mirror) Save(r probe.Result) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failed {
		return nil
	}
	// O horário serve de chave; duas sondagens no mesmo instante avançam 1 ns.
	id := max(r.CheckedAt.UnixNano(), m.lastID+1)
	m.lastID = id
	_, err := fmt.Fprintf(m.in, "INSERT INTO checks VALUES (%d, %s, %d, %t, %s, %s);\n",
		id, quote(r.Target), r.CheckedAt.UnixMilli(), r.OK, strconv.FormatFloat(r.TotalMs, 'f', 3, 64), quote(r.Err))
	if err != nil {
		m.failed = true
		return fmt.Errorf("minidb encerrou; cópia desligada: %w", err)
	}
	return nil
}

// quote produz um literal de uma linha. O minidb não aceita chave de índice
// acima de cerca de 750 bytes, por isso o corte.
func quote(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 500 {
		s = s[:500]
	}
	return "'" + strings.ReplaceAll(strings.ToValidUTF8(s, ""), "'", "''") + "'"
}

// Close encerra a entrada e espera o minidb confirmar o que recebeu.
func (m *Mirror) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failed = true
	_ = m.in.Close()
	if err := m.cmd.Wait(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(m.stderr.String()))
	}
	return nil
}
