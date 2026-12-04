package tlspolicy

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestParseMode(t *testing.T) {
	for _, m := range Modes {
		got, err := ParseMode(string(m))
		if err != nil || got != m {
			t.Errorf("ParseMode(%q) = %q, %v", m, got, err)
		}
	}
	if got, err := ParseMode(""); err != nil || got != Default {
		t.Errorf("ParseMode(\"\") = %q, %v; want default %q", got, err, Default)
	}
	if _, err := ParseMode("pq"); err == nil {
		t.Error("ParseMode(\"pq\") succeeded, want error")
	}
}

func TestDefaultIsHybridPreferred(t *testing.T) {
	if Default != HybridPreferred {
		t.Fatalf("Default = %q, want %q", Default, HybridPreferred)
	}
}

func hasP256(groups []tls.CurveID) bool {
	return slices.Contains(groups, tls.CurveP256) || slices.Contains(groups, tls.SecP256r1MLKEM768)
}

func TestGroups(t *testing.T) {
	cases := []struct {
		mode       Mode
		want       []tls.CurveID
		wantP256   bool
		allHybrids bool
	}{
		{HybridPreferred, []tls.CurveID{tls.X25519MLKEM768, tls.SecP384r1MLKEM1024, tls.X25519, tls.CurveP384}, false, false},
		{HybridOnly, []tls.CurveID{tls.X25519MLKEM768, tls.SecP384r1MLKEM1024}, false, true},
		{Compat, []tls.CurveID{tls.X25519MLKEM768, tls.SecP384r1MLKEM1024, tls.SecP256r1MLKEM768, tls.X25519, tls.CurveP384, tls.CurveP256}, true, false},
	}
	for _, c := range cases {
		got, err := Groups(c.mode)
		if err != nil {
			t.Fatalf("Groups(%q): %v", c.mode, err)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("Groups(%q) = %v, want %v", c.mode, got, c.want)
		}
		if hasP256(got) != c.wantP256 {
			t.Errorf("Groups(%q) P-256 present = %v, want %v", c.mode, hasP256(got), c.wantP256)
		}
		if !IsHybrid(got[0]) {
			t.Errorf("Groups(%q) does not lead with a hybrid group: %v", c.mode, got)
		}
		if c.allHybrids {
			for _, g := range got {
				if !IsHybrid(g) {
					t.Errorf("Groups(%q) includes non-hybrid %v", c.mode, g)
				}
			}
		}
	}
	if _, err := Groups("bogus"); err == nil {
		t.Error("Groups(bogus) succeeded, want error")
	}
}

func TestGroupsReturnsFreshSlice(t *testing.T) {
	a, _ := Groups(HybridOnly)
	a[0] = tls.CurveP256
	b, _ := Groups(HybridOnly)
	if b[0] != tls.X25519MLKEM768 {
		t.Fatal("mutating a returned slice changed the package's group list")
	}
}

func TestClientConfigMinVersion(t *testing.T) {
	for mode, want := range map[Mode]uint16{
		HybridPreferred: tls.VersionTLS12,
		Compat:          tls.VersionTLS12,
		HybridOnly:      tls.VersionTLS13,
	} {
		cfg, err := ClientConfig(mode, "x", nil)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.MinVersion != want {
			t.Errorf("%s: MinVersion = %x, want %x", mode, cfg.MinVersion, want)
		}
		if cfg.VerifyConnection != nil {
			t.Errorf("%s: VerifyConnection set without a counter", mode)
		}
	}
}

func TestHandshakeCounterReusesRegistration(t *testing.T) {
	reg := prometheus.NewRegistry()
	a := HandshakeCounter(reg)
	b := HandshakeCounter(reg)
	if a != b {
		t.Fatal("second HandshakeCounter call returned a different collector")
	}
}

func TestTransportKeepsProxyFromEnvironment(t *testing.T) {
	tr, err := Transport(Default, "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Proxy == nil {
		t.Error("Transport dropped http.DefaultTransport's Proxy func")
	}
	if !slices.Equal(tr.TLSClientConfig.CurvePreferences, mustGroups(t, Default)) {
		t.Errorf("CurvePreferences = %v", tr.TLSClientConfig.CurvePreferences)
	}
}

func mustGroups(t *testing.T, m Mode) []tls.CurveID {
	t.Helper()
	g, err := Groups(m)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// handshake runs one HTTPS request from a client in mode against a TLS server
// configured by serverCfg, and returns the counter and the request error.
func handshake(t *testing.T, mode Mode, serverCfg func(*tls.Config)) (*prometheus.CounterVec, error) {
	t.Helper()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	srv.TLS = &tls.Config{}
	serverCfg(srv.TLS)
	srv.StartTLS()
	t.Cleanup(srv.Close)

	reg := prometheus.NewRegistry()
	counter := HandshakeCounter(reg)
	tr, err := Transport(mode, "test", counter)
	if err != nil {
		t.Fatal(err)
	}
	tr.Proxy = nil
	tr.TLSClientConfig.RootCAs = srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	t.Cleanup(tr.CloseIdleConnections)

	resp, err := (&http.Client{Transport: tr}).Get(srv.URL)
	if err == nil {
		resp.Body.Close()
	}
	return counter, err
}

func TestHandshake_DefaultNegotiatesHybrid(t *testing.T) {
	counter, err := handshake(t, Default, func(*tls.Config) {})
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(counter.WithLabelValues("test", "TLS 1.3", "X25519MLKEM768", "true")); got != 1 {
		t.Errorf("hybrid handshake count = %v, want 1", got)
	}
}

func TestHandshake_DefaultFallsBackToClassical(t *testing.T) {
	counter, err := handshake(t, Default, func(c *tls.Config) {
		c.CurvePreferences = []tls.CurveID{tls.CurveP384}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(counter.WithLabelValues("test", "TLS 1.3", "CurveP384", "false")); got != 1 {
		t.Errorf("classical handshake count = %v, want 1", got)
	}
}

func TestHandshake_DefaultRefusesP256OnlyPeer(t *testing.T) {
	_, err := handshake(t, Default, func(c *tls.Config) {
		c.CurvePreferences = []tls.CurveID{tls.CurveP256}
	})
	if err == nil {
		t.Fatal("default mode negotiated with a P-256-only server")
	}
}

func TestHandshake_CompatAcceptsP256OnlyPeer(t *testing.T) {
	counter, err := handshake(t, Compat, func(c *tls.Config) {
		c.CurvePreferences = []tls.CurveID{tls.CurveP256}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(counter.WithLabelValues("test", "TLS 1.3", "CurveP256", "false")); got != 1 {
		t.Errorf("P-256 handshake count = %v, want 1", got)
	}
}

func TestHandshake_HybridOnlyRefusesClassicalPeer(t *testing.T) {
	_, err := handshake(t, HybridOnly, func(c *tls.Config) {
		c.CurvePreferences = []tls.CurveID{tls.X25519}
	})
	if err == nil {
		t.Fatal("hybrid-only mode negotiated a classical group")
	}
}

func TestHandshake_HybridOnlyRefusesTLS12(t *testing.T) {
	_, err := handshake(t, HybridOnly, func(c *tls.Config) {
		c.MaxVersion = tls.VersionTLS12
	})
	if err == nil {
		t.Fatal("hybrid-only mode accepted TLS 1.2")
	}
}

func TestHandshake_TLS12RecordedAsUnknownGroup(t *testing.T) {
	counter, err := handshake(t, Default, func(c *tls.Config) {
		c.MaxVersion = tls.VersionTLS12
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := testutil.ToFloat64(counter.WithLabelValues("test", "TLS 1.2", "unknown", "false")); got != 1 {
		t.Errorf("TLS 1.2 handshake count = %v, want 1", got)
	}
}

func TestWithoutP256(t *testing.T) {
	compat := mustGroups(t, Compat)
	got := WithoutP256(compat)
	if hasP256(got) {
		t.Errorf("WithoutP256 left a P-256 group: %v", got)
	}
	if !slices.Equal(got, mustGroups(t, HybridPreferred)) {
		t.Errorf("WithoutP256(compat) = %v, want the hybrid-preferred set", got)
	}
	if !hasP256(compat) {
		t.Error("WithoutP256 modified its input")
	}
}

// The counter is taken at certificate verification, before the handshake
// finishes, so a failure after that point is still counted. This pins the
// documented behaviour (docs/monitoring.md).
func TestHandshake_FailureAfterVerificationIsCounted(t *testing.T) {
	counter, err := handshake(t, Default, func(c *tls.Config) {
		c.MaxVersion = tls.VersionTLS12
		c.ClientAuth = tls.RequireAnyClientCert
	})
	if err == nil {
		t.Fatal("server requiring a client certificate accepted a client without one")
	}
	if got := testutil.ToFloat64(counter.WithLabelValues("test", "TLS 1.2", "unknown", "false")); got != 1 {
		t.Errorf("count = %v, want 1 (counted at verification, before the failure)", got)
	}
}
