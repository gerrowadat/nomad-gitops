package gitwatch

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	gitclient "github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/gerrowadat/nomad-gitops/internal/config"
	"github.com/gerrowadat/nomad-gitops/internal/tlspolicy"
)

// restoreHTTPS puts go-git's http and https transports back after a test
// replaces them.
func restoreHTTPS(t *testing.T) {
	t.Helper()
	prevHTTPS, prevHTTP := gitclient.Protocols["https"], gitclient.Protocols["http"]
	t.Cleanup(func() {
		gitclient.InstallProtocol("https", prevHTTPS)
		gitclient.InstallProtocol("http", prevHTTP)
	})
}

// httpsClient digs the *http.Client out of go-git's installed https
// transport. go-git does not export it, so this uses reflection on the
// unexported field; the test fails loudly if go-git's layout changes.
func httpsClient(t *testing.T) *http.Client {
	t.Helper()
	return protocolClient(t, "https")
}

func protocolClient(t *testing.T, scheme string) *http.Client {
	t.Helper()
	v := reflect.ValueOf(gitclient.Protocols[scheme]).Elem().FieldByName("client")
	if !v.IsValid() {
		t.Fatal("go-git https transport has no client field; update this test")
	}
	return (*http.Client)(v.UnsafePointer())
}

func TestNewWithRegistry_InstallsHTTPSTransport(t *testing.T) {
	restoreHTTPS(t)
	before := gitclient.Protocols["https"]
	reg := prometheus.NewRegistry()
	NewWithRegistry(&config.Config{TLSKeyExchange: "hybrid-only"}, nil, reg)
	if gitclient.Protocols["https"] == before {
		t.Fatal("https transport was not replaced")
	}
	tr, ok := httpsClient(t).Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport is %T, want *http.Transport (go-git clones it for CA bundles)", httpsClient(t).Transport)
	}
	want, _ := tlspolicy.Groups(tlspolicy.HybridOnly)
	if !reflect.DeepEqual(tr.TLSClientConfig.CurvePreferences, want) {
		t.Errorf("CurvePreferences = %v, want %v", tr.TLSClientConfig.CurvePreferences, want)
	}
}

func TestNewWithRegistry_InvalidModeKeepsExistingTransport(t *testing.T) {
	restoreHTTPS(t)
	before := gitclient.Protocols["https"]
	NewWithRegistry(&config.Config{TLSKeyExchange: "nope"}, nil, prometheus.NewRegistry())
	if gitclient.Protocols["https"] != before {
		t.Fatal("an invalid mode replaced the https transport")
	}
}

// The installed transport negotiates a hybrid group and records it under
// target="git".
func TestHTTPSTransport_NegotiatesHybrid(t *testing.T) {
	restoreHTTPS(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.TLS = &tls.Config{}
	srv.StartTLS()
	t.Cleanup(srv.Close)

	reg := prometheus.NewRegistry()
	NewWithRegistry(&config.Config{}, nil, reg)
	tr := httpsClient(t).Transport.(*http.Transport)
	tr.TLSClientConfig.RootCAs = srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	t.Cleanup(tr.CloseIdleConnections)

	resp, err := (&http.Client{Transport: tr}).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	c := tlspolicy.HandshakeCounter(reg)
	if got := testutil.ToFloat64(c.WithLabelValues("git", "TLS 1.3", "X25519MLKEM768", "true")); got != 1 {
		t.Errorf("hybrid git handshakes = %v, want 1", got)
	}
}

func TestHTTPSTransport_DisableP256OverridesCompat(t *testing.T) {
	restoreHTTPS(t)
	NewWithRegistry(&config.Config{TLSKeyExchange: "compat", GitDisableP256: true}, nil, prometheus.NewRegistry())
	got := httpsClient(t).Transport.(*http.Transport).TLSClientConfig.CurvePreferences
	for _, g := range got {
		if g == tls.CurveP256 || g == tls.SecP256r1MLKEM768 {
			t.Errorf("P-256 group %v offered with --git-disable-p256", g)
		}
	}

	NewWithRegistry(&config.Config{TLSKeyExchange: "compat"}, nil, prometheus.NewRegistry())
	got = httpsClient(t).Transport.(*http.Transport).TLSClientConfig.CurvePreferences
	want, _ := tlspolicy.Groups(tlspolicy.Compat)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("without the flag, compat groups = %v, want %v", got, want)
	}
}

// go-git follows an http:// to https:// redirect with the client the request
// started on, so the "http" entry must carry the policy too.
func TestHTTPTransport_RedirectToHTTPSUsesPolicy(t *testing.T) {
	restoreHTTPS(t)
	tlsSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	tlsSrv.TLS = &tls.Config{}
	tlsSrv.StartTLS()
	t.Cleanup(tlsSrv.Close)
	plain := httptest.NewServer(http.RedirectHandler(tlsSrv.URL, http.StatusFound))
	t.Cleanup(plain.Close)

	reg := prometheus.NewRegistry()
	NewWithRegistry(&config.Config{}, nil, reg)
	if gitclient.Protocols["http"] != gitclient.Protocols["https"] {
		t.Fatal("http and https use different go-git clients")
	}
	hc := protocolClient(t, "http")
	tr := hc.Transport.(*http.Transport)
	tr.TLSClientConfig.RootCAs = tlsSrv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	t.Cleanup(tr.CloseIdleConnections)

	resp, err := hc.Get(plain.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	c := tlspolicy.HandshakeCounter(reg)
	if got := testutil.ToFloat64(c.WithLabelValues("git", "TLS 1.3", "X25519MLKEM768", "true")); got != 1 {
		t.Errorf("hybrid handshakes after redirect = %v, want 1", got)
	}
}
