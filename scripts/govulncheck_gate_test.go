// Package scripts holds tests for the shell scripts in this directory.
package scripts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGovulncheckGate(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not in PATH")
	}
	const config = `{"config":{"scanner_name":"govulncheck"}}`
	for _, tc := range []struct {
		name, input string
		wantExit    int
		wantOutput  string
	}{
		{"clean", config, 0, "No reachable"},
		{"reachable and fixable", config + `
			{"finding":{"osv":"GO-1","fixed_version":"v1.27.5","trace":[{"module":"stdlib"}]}}
			{"finding":{"osv":"GO-1","fixed_version":"v1.27.5","trace":[{"module":"stdlib","package":"net/http","function":"Do"}]}}`,
			1, "GO-1: stdlib, fixed in v1.27.5"},
		{"imported but not called", config + `
			{"finding":{"osv":"GO-2","fixed_version":"v1.0.1","trace":[{"module":"example.com/m","package":"example.com/m"}]}}`,
			0, "No reachable"},
		{"reachable with no fix", config + `
			{"finding":{"osv":"GO-3","trace":[{"module":"example.com/m","package":"example.com/m","function":"F"}]}}`,
			0, "No reachable"},
		{"empty output", "", 2, "not govulncheck JSON"},
		{"not json", "govulncheck: loading packages: error", 2, "not govulncheck JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "out.json")
			if err := os.WriteFile(file, []byte(tc.input), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("sh", "govulncheck-gate.sh", file).CombinedOutput()
			exit := 0
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				exit = exitErr.ExitCode()
			} else if err != nil {
				t.Fatalf("running gate: %v", err)
			}
			if exit != tc.wantExit {
				t.Errorf("exit = %d, want %d; output:\n%s", exit, tc.wantExit, out)
			}
			if !strings.Contains(string(out), tc.wantOutput) {
				t.Errorf("output %q does not contain %q", out, tc.wantOutput)
			}
		})
	}
}
