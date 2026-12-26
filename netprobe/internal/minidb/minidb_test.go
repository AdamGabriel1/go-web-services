package minidb

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AdamGabriel1/go-web-services/netprobe/internal/probe"
)

// Usa o minidb de verdade, compilado do projeto vizinho.
func TestMirrorSurvivesReopen(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "minidb")
	build := exec.Command("go", "build", "-o", bin, "./cmd/minidb")
	build.Dir = "../../../minidb"
	if out, err := build.CombinedOutput(); err != nil {
		t.Skipf("projeto minidb indisponível: %v %s", err, out)
	}
	t.Setenv("MINIDB_BIN", bin)
	path := filepath.Join(t.TempDir(), "h.db")
	at := time.Now()
	for i := 0; i < 2; i++ {
		m, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 2; j++ { // mesmo instante: a chave não pode colidir
			if err := m.Save(probe.Result{Target: "d'água", CheckedAt: at.Add(time.Duration(i) * time.Second), TotalMs: 1.5, Err: "linha 1\n.quit"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
	q := exec.Command(bin, path)
	q.Stdin = strings.NewReader("SELECT error FROM checks WHERE target = 'd''água';\n.verify\n")
	out, err := q.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "(4 linhas)") || !strings.Contains(string(out), "íntegro") {
		t.Fatalf("%v\n%s", err, out)
	}
}
