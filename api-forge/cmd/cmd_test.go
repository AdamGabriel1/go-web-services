package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// executeCmd is a small helper to run a subcommand by parsing args. It
// captures stdout/stderr and returns them along with the exit code.
func executeCmd(args ...string) (stdout, stderr string, code int) {
	// We rebind rootCmd's flags by reconstructing it each call to avoid state
	// leaking between tests. We rely on the same factory used in Execute().
	var outBuf, errBuf bytes.Buffer
	root := buildRoot(&outBuf, &errBuf)
	root.SetArgs(args)
	code = ExitOK
	if err := root.Execute(); err != nil {
		code = exitCodeFor(err)
		PrintErrTo(&errBuf, err)
	}
	return outBuf.String(), errBuf.String(), code
}

func TestExecute_Version(t *testing.T) {
	out, _, code := executeCmd("version")
	assert.Equal(t, ExitOK, code)
	assert.Contains(t, out, "api-forge")
}

func TestExecute_List(t *testing.T) {
	out, _, code := executeCmd("list")
	assert.Equal(t, ExitOK, code)
	assert.Contains(t, out, "fastify")
	assert.Contains(t, out, "gin")
	assert.Contains(t, out, "spring")
}

func TestExecute_ListJSON(t *testing.T) {
	out, _, code := executeCmd("list", "--json")
	assert.Equal(t, ExitOK, code)
	assert.Contains(t, out, `"name": "fastify"`)
	assert.Contains(t, out, `"features":`)
}

func TestExecute_List_UnknownStackFilter(t *testing.T) {
	_, _, code := executeCmd("list", "--stack=nope")
	assert.NotEqual(t, ExitOK, code)
}

func TestExecute_New_DryRun(t *testing.T) {
	out, _, code := executeCmd("new", "myapi", "--stack=fastify", "--auth=jwt", "--db=postgres", "--docker", "--ci=github", "--dry-run")
	assert.Equal(t, ExitOK, code)
	assert.Contains(t, out, "[dry-run] stack: fastify")
	assert.Contains(t, out, "Dockerfile")
	assert.Contains(t, out, "ci.yml")
	assert.Contains(t, out, "auth.js")
	assert.Contains(t, out, "npm install")
}

func TestExecute_New_OAuthWithoutDB_FailsWithExit2(t *testing.T) {
	_, stderr, code := executeCmd("new", "myapi", "--stack=fastify", "--auth=oauth")
	assert.Equal(t, ExitValidation, code)
	assert.Contains(t, stderr, "oauth")
}

func TestExecute_New_InvalidName_FailsWithExit2(t *testing.T) {
	_, stderr, code := executeCmd("new", "Bad_Name", "--stack=fastify")
	assert.Equal(t, ExitValidation, code)
	assert.NotEmpty(t, stderr)
}

func TestExecute_New_UnknownStack_Fails(t *testing.T) {
	_, _, code := executeCmd("new", "myapi", "--stack=nope")
	assert.Equal(t, ExitValidation, code)
}

func TestExecute_New_NoStackInCI_Fails(t *testing.T) {
	// Simulate non-TTY by passing --yes; --yes triggers non-interactive path
	// which then requires --stack.
	_, stderr, code := executeCmd("new", "myapi", "--yes")
	assert.Equal(t, ExitValidation, code)
	assert.Contains(t, stderr, "--stack")
}

func TestExecute_New_VarFlag_BadFormat(t *testing.T) {
	_, stderr, code := executeCmd("new", "myapi", "--stack=fastify", "--var=nodash", "--yes")
	assert.NotEqual(t, ExitOK, code)
	assert.Contains(t, stderr, "key=value")
}

func TestExecute_New_VarFlag_Accepted(t *testing.T) {
	out, _, code := executeCmd("new", "myapi", "--stack=fastify", "--var=foo=bar", "--dry-run")
	assert.Equal(t, ExitOK, code)
	assert.Contains(t, out, "[dry-run]")
}

func TestExecute_New_UnknownFlag(t *testing.T) {
	_, _, code := executeCmd("new", "myapi", "--bogus-flag=x")
	assert.NotEqual(t, ExitOK, code)
}

func TestExecute_New_HelpRenders(t *testing.T) {
	out, _, code := executeCmd("help", "new")
	assert.Equal(t, ExitOK, code)
	// Help should mention --stack at minimum.
	assert.True(t, strings.Contains(out, "--stack"))
}

func TestExitCodeFor_Nil(t *testing.T) {
	assert.Equal(t, ExitOK, exitCodeFor(nil))
}

func TestExitCodeFor_GenericErr(t *testing.T) {
	assert.Equal(t, ExitGeneric, exitCodeFor(errStr("boom")))
}

type errStr string

func (e errStr) Error() string { return string(e) }
