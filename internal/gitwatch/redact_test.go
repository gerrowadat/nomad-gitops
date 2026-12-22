package gitwatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/gerrowadat/nomad-gitops/internal/config"
)

// captureLogs redirects the default slog logger to a buffer for the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

func TestRedactURLCredentials(t *testing.T) {
	for in, want := range map[string]string{
		"https://user:pw@example.com/r.git":      "https://example.com/r.git",
		"https://ghp_tok@example.com/r.git":      "https://example.com/r.git",
		"HTTPS://user:p@ss@example.com/r.git":    "HTTPS://example.com/r.git",
		"ssh://git:pw@example.com/r.git":         "ssh://git@example.com/r.git",
		"ssh://git@example.com/r.git":            "ssh://git@example.com/r.git",
		"git@example.com:org/r.git":              "git@example.com:org/r.git",
		"https://example.com/@scope/r.git":       "https://example.com/@scope/r.git",
		"/local/path":                            "/local/path",
		`Get "https://u:pw@example.com/r": nope`: `Get "https://example.com/r": nope`,
	} {
		if got := redactURLCredentials(in); got != want {
			t.Errorf("redactURLCredentials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactError(t *testing.T) {
	if redactError(nil) != nil {
		t.Error("redactError(nil) should be nil")
	}
	sentinel := errors.New("boom")
	err := redactError(fmt.Errorf("https://tok@example.com/r: %w", sentinel))
	if !errors.Is(err, sentinel) {
		t.Error("redactError should keep the error chain")
	}
	if strings.Contains(err.Error(), "tok") {
		t.Errorf("credential left in message: %v", err)
	}
}

// TestClone_URLCredentialsNotLogged covers both userinfo forms, through the
// real clone path so go-git's and net/http's own error text is included.
func TestClone_URLCredentialsNotLogged(t *testing.T) {
	for _, userinfo := range []string{"user:SEKRIT", "SEKRIT"} {
		logs := captureLogs(t)
		w := newTestWatcher(&config.Config{RepoURL: "https://" + userinfo + "@127.0.0.1:1/x.git", Branch: "main"}, nil)
		err := w.Clone(context.Background())
		if err == nil {
			t.Fatal("Clone should fail: nothing listens on port 1")
		}
		w.reclone(context.Background())
		if strings.Contains(err.Error(), "SEKRIT") {
			t.Errorf("credential in error: %v", err)
		}
		if strings.Contains(logs.String(), "SEKRIT") {
			t.Errorf("credential in logs: %s", logs)
		}
	}
}
