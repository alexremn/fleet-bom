// SPDX-License-Identifier: Apache-2.0

package action_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// stubScanner stands in for fleet-bom. It records its arguments, one NUL-ended
// argument each, in a file named after the output format.
const stubScanner = `#!/bin/sh
prev= format=
for a in "$@"; do
	[ "$prev" = -o ] && [ -z "$format" ] && format=$a
	prev=$a
done
printf '%s\0' "$@" >"$STUB_LOG/args.$format"
echo "report:$format"
echo "${STUB_STDERR:-stderr of $format}" >&2
[ "$format" = sarif ] && exit "$STUB_EXIT"
exit 1
`

// stubGo stands in for the Go toolchain: it records how it was called and
// "builds" the stub scanner.
const stubGo = `#!/bin/sh
printf '%s\0' "$@" >"$STUB_LOG/go.args"
echo "$CGO_ENABLED $GOFLAGS $GOWORK $GOTOOLCHAIN" >"$STUB_LOG/go.env"
[ "$STUB_GO_EXIT" = 0 ] || { echo "go: the reason" >&2; exit "$STUB_GO_EXIT"; }
while [ "$1" != -o ]; do shift; done
cp "$STUB_LOG/fleet-bom" "$2"
`

// fixture is one simulated runner.
type fixture struct {
	workspace, temp, log string
	noGo                 bool
	isRoot               bool // run the manifest at the root of the repository
	env                  map[string]string
}

type result struct {
	code    int
	log     string // stdout and stderr
	outputs string
	summary string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{workspace: t.TempDir(), temp: t.TempDir(), log: t.TempDir(), env: map[string]string{}}
	writeExecutable(t, filepath.Join(f.log, "fleet-bom"), stubScanner)
	writeExecutable(t, filepath.Join(f.log, "bin", "go"), stubGo)
	return f
}

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// toolsOnly returns a directory for PATH with nothing but the tools that the
// script and the stubs use, so that a go of the machine is out of reach.
func toolsOnly(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"bash", "cp", "dirname", "mkdir", "touch"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(dir, tool)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

var inputExpr = regexp.MustCompile(`^\$\{\{ inputs\.([a-z-]+) \}\}$`)

// run does what the runner does: it resolves the env of the step in action.yml
// from the inputs and their defaults, then runs the step's script in the workspace.
func (f *fixture) run(t *testing.T, inputs map[string]string) result {
	t.Helper()
	m := readManifest(t)
	actionDir, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	script := m.Runs.Steps[0].Run
	if f.isRoot {
		actionDir = filepath.Dir(actionDir)
		script = strings.Replace(script, "/entrypoint.sh", "/action/entrypoint.sh", 1) // the only difference, see manifest_test.go
	}
	outputs, summary := filepath.Join(f.log, "outputs"), filepath.Join(f.log, "summary")
	path := toolsOnly(t)
	if !f.noGo {
		path = filepath.Join(f.log, "bin") + ":" + path
	}
	env := []string{"PATH=" + path, "RUNNER_TEMP=" + f.temp, "GITHUB_ACTION_PATH=" + actionDir,
		"GITHUB_OUTPUT=" + outputs, "GITHUB_STEP_SUMMARY=" + summary,
		"STUB_LOG=" + f.log, "STUB_EXIT=0", "STUB_GO_EXIT=0", "GOTOOLCHAIN=local"}
	for name, expr := range m.Runs.Steps[0].Env {
		input := inputExpr.FindStringSubmatch(expr)
		if input == nil {
			t.Fatalf("env %s is not a plain input: %s", name, expr)
		}
		value, given := inputs[input[1]]
		if !given {
			value = m.Inputs[input[1]].Default
		}
		env = append(env, name+"="+value)
	}
	for name, value := range f.env {
		env = append(env, name+"="+value)
	}

	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
	cmd.Dir, cmd.Env = f.workspace, env
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return result{cmd.ProcessState.ExitCode(), string(out), readIfPresent(t, outputs), readIfPresent(t, summary)}
}

func readIfPresent(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(raw)
}

// args returns the recorded arguments of one call, or nil when it did not happen.
func (f *fixture) args(t *testing.T, call string) []string {
	t.Helper()
	raw := readIfPresent(t, filepath.Join(f.log, call))
	if raw == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(raw, "\x00"), "\x00")
}
