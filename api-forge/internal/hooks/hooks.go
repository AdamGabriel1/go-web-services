// Package hooks executes the post_generate hooks declared in a stack's
// manifest. Hooks are ONLY ever sourced from embedded manifests — they are
// never user-supplied at runtime. This is a deliberate security boundary:
// `--var` cannot inject commands.
package hooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/AdamGabriel1/go-web-services/api-forge/internal/template"
)

// DefaultTimeout caps the wall-clock for any single hook.
const DefaultTimeout = 5 * time.Minute

// ErrTimeout is returned when a hook exceeds the timeout.
var ErrTimeout = errors.New("hook timed out")

// ErrHook is a non-timeout hook failure (non-zero exit code, missing binary,
// etc.). The wrapped cause carries the underlying *exec.ExitError.
type ErrHook struct {
	Cmd    string
	Cause  error
	Stderr string
}

func (e *ErrHook) Error() string {
	return fmt.Sprintf("hook %q failed: %v", e.Cmd, e.Cause)
}

func (e *ErrHook) Unwrap() error { return e.Cause }

// Runner executes hooks inside a working directory.
type Runner struct {
	Dir     string
	Timeout time.Duration
	Env     []string
}

// ShouldRun reports whether a hook fires given the active features. The `when`
// field accepts:
//
//   - "always"  → run unconditionally
//   - "ci"      → run when --ci is set (alias of any CI provider)
//   - a feature name (e.g. "docker", "auth") → run when that feature is active
//
// Anything else is treated as "never".
func ShouldRun(h template.Hook, activeFeatures []string) bool {
	switch h.When {
	case "", "always":
		return true
	}
	for _, f := range activeFeatures {
		if h.When == f {
			return true
		}
		if h.When == "ci" && f == "ci" {
			return true
		}
	}
	return false
}

// Run executes the hook in the runner's directory. It uses the platform shell
// to parse the command string. Output is streamed to stderr by default; the
// last 4 KiB of stderr is captured for error messages.
func (r *Runner) Run(ctx context.Context, h template.Hook) error {
	timeout := r.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	shell, flag := detectShell()
	cmd := exec.CommandContext(ctx, shell, flag, h.Cmd)
	cmd.Dir = r.Dir
	if len(r.Env) > 0 {
		cmd.Env = append(os.Environ(), r.Env...)
	}

	var stderrBuf bytes.Buffer
	cmd.Stdout = os.Stdout
	cmd.Stderr = ioTee(os.Stderr, &stderrBuf, 4*1024)
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("%w: %s after %s", ErrTimeout, h.Cmd, timeout)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return &ErrHook{Cmd: h.Cmd, Cause: exitErr, Stderr: stderrBuf.String()}
		}
		return &ErrHook{Cmd: h.Cmd, Cause: err, Stderr: stderrBuf.String()}
	}
	return nil
}

// RunAll runs every hook whose `when` matches, in declared order. The first
// failure stops execution and is returned.
func (r *Runner) RunAll(ctx context.Context, hooks []template.Hook, activeFeatures []string) error {
	for _, h := range hooks {
		if !ShouldRun(h, activeFeatures) {
			continue
		}
		if err := r.Run(ctx, h); err != nil {
			return err
		}
	}
	return nil
}

// detectShell returns the shell and its `-c` flag equivalent for the current
// OS. On Windows we prefer cmd.exe; elsewhere /bin/sh.
func detectShell() (string, string) {
	if runtime.GOOS == "windows" {
		return "cmd", "/c"
	}
	return "/bin/sh", "-c"
}

// ioTee returns a writer that copies writes to both dst and ring, keeping at
// most the last `limit` bytes in `ring`.
func ioTee(dst interface{ Write([]byte) (int, error) }, ring *bytes.Buffer, limit int) *ringBuffer {
	return &ringBuffer{dst: dst, ring: ring, limit: limit}
}

type ringBuffer struct {
	dst   interface{ Write([]byte) (int, error) }
	ring  *bytes.Buffer
	limit int
}

func (r *ringBuffer) Write(p []byte) (int, error) {
	n, err := r.dst.Write(p)
	if r.limit > 0 {
		// Append, then trim from the front if over limit.
		r.ring.Write(p)
		if r.ring.Len() > r.limit {
			over := r.ring.Len() - r.limit
			r.ring.Next(over)
		}
	}
	return n, err
}

// AbsOut is a small helper that joins a relative path with the runner's Dir.
// It is exposed so callers can format error messages with the absolute path
// of the partially-generated project.
func (r *Runner) AbsOut(rel string) string {
	abs, err := filepath.Abs(filepath.Join(r.Dir, rel))
	if err != nil {
		return filepath.Join(r.Dir, rel)
	}
	return abs
}

// FormatNextSteps returns the per-stack next-step instructions to print after
// a successful generation. It uses the manifest's `run.cmd` block.
func FormatNextSteps(m *template.Manifest, outDir string) string {
	if len(m.Run.Cmd) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Next steps:\n")
	for _, c := range m.Run.Cmd {
		fmt.Fprintf(&b, "  cd %s && %s\n", outDir, c)
	}
	return b.String()
}
