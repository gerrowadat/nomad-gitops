package nomad

import (
	"crypto/tls"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	nomadapi "github.com/hashicorp/nomad/api"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/gerrowadat/nomad-gitops/internal/config"
	"github.com/gerrowadat/nomad-gitops/internal/tlspolicy"
)

func TestNomadHTTPClient_AppliesKeyExchangeMode(t *testing.T) {
	for _, mode := range tlspolicy.Modes {
		nc := nomadapi.DefaultConfig()
		nc.Address = "https://nomad.example:4646"
		hc, err := nomadHTTPClient(&config.Config{TLSKeyExchange: string(mode)}, nc, prometheus.NewRegistry())
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		tr := hc.Transport.(*http.Transport)
		want, _ := tlspolicy.Groups(mode)
		if !slices.Equal(tr.TLSClientConfig.CurvePreferences, want) {
			t.Errorf("%s: CurvePreferences = %v, want %v", mode, tr.TLSClientConfig.CurvePreferences, want)
		}
		if tr.ForceAttemptHTTP2 {
			t.Errorf("%s: HTTP/2 enabled; nomadapi forces HTTP/1", mode)
		}
	}
}

func TestNomadHTTPClient_EmptyModeIsDefault(t *testing.T) {
	nc := nomadapi.DefaultConfig()
	nc.Address = "https://nomad.example:4646"
	hc, err := nomadHTTPClient(&config.Config{}, nc, prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := tlspolicy.Groups(tlspolicy.Default)
	if got := hc.Transport.(*http.Transport).TLSClientConfig.CurvePreferences; !slices.Equal(got, want) {
		t.Errorf("CurvePreferences = %v, want %v", got, want)
	}
}

func TestNomadHTTPClient_UnixSocketLeftToNomadAPI(t *testing.T) {
	// nomadapi recognises a unix socket by parsed scheme, so every form with
	// scheme "unix" must be left to it; a supplied HttpClient would bypass its
	// socket dialer.
	for _, addr := range []string{
		"unix:///var/run/nomad.sock",
		"unix:/var/run/nomad.sock",
		"UNIX:///var/run/nomad.sock",
	} {
		nc := nomadapi.DefaultConfig()
		nc.Address = addr
		hc, err := nomadHTTPClient(&config.Config{}, nc, prometheus.NewRegistry())
		if err != nil || hc != nil {
			t.Errorf("%s: got %v, %v; want nil client for a unix socket", addr, hc, err)
		}
	}
}

func TestNomadHTTPClient_InvalidModeRejected(t *testing.T) {
	nc := nomadapi.DefaultConfig()
	if _, err := nomadHTTPClient(&config.Config{TLSKeyExchange: "nope"}, nc, prometheus.NewRegistry()); err == nil {
		t.Fatal("invalid mode accepted")
	}
}

// The NOMAD_CACERT-style settings must still be applied: nomadapi skips its
// own ConfigureTLS when an HttpClient is supplied.
func TestNomadHTTPClient_AppliesNomadTLSSettings(t *testing.T) {
	nc := nomadapi.DefaultConfig()
	nc.Address = "https://nomad.example:4646"
	nc.TLSConfig = &nomadapi.TLSConfig{CACert: filepath.Join(t.TempDir(), "missing.pem")}
	if _, err := nomadHTTPClient(&config.Config{}, nc, prometheus.NewRegistry()); err == nil {
		t.Fatal("missing CA file was not reported, so ConfigureTLS was not applied")
	}

	nc.TLSConfig = &nomadapi.TLSConfig{TLSServerName: "nomad.internal"}
	hc, err := nomadHTTPClient(&config.Config{}, nc, prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if got := hc.Transport.(*http.Transport).TLSClientConfig.ServerName; got != "nomad.internal" {
		t.Errorf("ServerName = %q, want nomad.internal", got)
	}
}

// End to end: a Differ pointed at an https Nomad negotiates a hybrid group and
// records it in nomad_gitops_tls_handshakes_total.
func TestNewDiffer_NomadOverTLSUsesHybridKeyExchange(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Nomad-Index", "1")
		_, _ = w.Write([]byte("[]"))
	}))
	srv.TLS = &tls.Config{}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	caFile := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(caFile, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOMAD_CACERT", caFile)
	t.Setenv("NOMAD_TOKEN", "")
	t.Setenv("NOMAD_SECRETS_DIR", "")

	reg := prometheus.NewRegistry()
	d, err := NewDifferWithRegistry(&config.Config{NomadAddr: srv.URL, NomadNamespace: "default"}, reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.nomadClient.Close)
	if _, _, err := d.nomadClient.Jobs().List(nil); err != nil {
		t.Fatalf("listing jobs over TLS: %v", err)
	}
	c := tlspolicy.HandshakeCounter(reg)
	if got := testutil.ToFloat64(c.WithLabelValues("nomad", "TLS 1.3", "X25519MLKEM768", "true")); got != 1 {
		t.Errorf("hybrid nomad handshakes = %v, want 1", got)
	}
}
