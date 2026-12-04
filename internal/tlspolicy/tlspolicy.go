// Package tlspolicy builds the TLS client configuration nomad-gitops uses for
// its outbound HTTPS connections (the Nomad API and git over https://).
//
// The policy is about key exchange. By default the client offers hybrid
// post-quantum groups (an ML-KEM KEM combined with a classical ECDH) and a
// short list of classical fallbacks, and leaves out every group built on
// NIST P-256, which is being phased out. Go chooses among the offered groups
// using its own internal preference order (Config.CurvePreferences order is
// ignored), and that order already puts the hybrids first, so the policy is
// expressed as the set offered rather than as an ordering.
package tlspolicy

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"time"
)

// Mode names a key-exchange policy. The values are what --tls-key-exchange
// accepts.
type Mode string

const (
	// HybridPreferred offers the hybrid post-quantum groups and falls back to
	// classical X25519 or P-384. No P-256 group is offered. TLS 1.2 is still
	// accepted (it has no hybrid groups, so it always falls back). Default.
	HybridPreferred Mode = "hybrid-preferred"
	// HybridOnly offers only the hybrid post-quantum groups and requires
	// TLS 1.3. A peer that cannot negotiate one of them fails the handshake.
	HybridOnly Mode = "hybrid-only"
	// Compat is HybridPreferred plus the P-256 groups (SecP256r1MLKEM768 and
	// CurveP256), for peers that offer nothing else. Hybrids are still
	// preferred.
	Compat Mode = "compat"
)

// Default is the mode used when none is configured.
const Default = HybridPreferred

// Modes lists the valid modes, for flag help and validation messages.
var Modes = []Mode{HybridPreferred, HybridOnly, Compat}

var (
	hybridGroups = []tls.CurveID{tls.X25519MLKEM768, tls.SecP384r1MLKEM1024}
	// classicalGroups deliberately omits CurveP256 (phased out) and CurveP521
	// (no meaningful deployment that lacks both X25519 and P-384).
	classicalGroups = []tls.CurveID{tls.X25519, tls.CurveP384}
	p256Groups      = []tls.CurveID{tls.SecP256r1MLKEM768, tls.CurveP256}
)

// ParseMode validates s as a Mode. An empty string means Default, so a
// config.Config built without going through flag parsing (tests, embedding)
// still gets the default policy.
func ParseMode(s string) (Mode, error) {
	if s == "" {
		return Default, nil
	}
	for _, m := range Modes {
		if string(m) == s {
			return m, nil
		}
	}
	return "", fmt.Errorf("unknown TLS key exchange mode %q (want one of %v)", s, Modes)
}

// Groups returns the key-exchange groups offered under m.
func Groups(m Mode) ([]tls.CurveID, error) {
	var out []tls.CurveID
	switch m {
	case HybridOnly:
		out = append(out, hybridGroups...)
	case HybridPreferred:
		out = append(out, hybridGroups...)
		out = append(out, classicalGroups...)
	case Compat:
		out = append(out, hybridGroups...)
		out = append(out, p256Groups[0])
		out = append(out, classicalGroups...)
		out = append(out, p256Groups[1])
	default:
		return nil, fmt.Errorf("unknown TLS key exchange mode %q", m)
	}
	return out, nil
}

// WithoutP256 returns groups with every P-256-based group removed (classical
// CurveP256 and the SecP256r1MLKEM768 hybrid). It returns a new slice.
func WithoutP256(groups []tls.CurveID) []tls.CurveID {
	out := make([]tls.CurveID, 0, len(groups))
	for _, g := range groups {
		if g == tls.CurveP256 || g == tls.SecP256r1MLKEM768 {
			continue
		}
		out = append(out, g)
	}
	return out
}

// IsHybrid reports whether id is a hybrid post-quantum key exchange.
func IsHybrid(id tls.CurveID) bool {
	switch id {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024:
		return true
	}
	return false
}

// ClientConfig returns a *tls.Config for mode m.
func ClientConfig(m Mode) (*tls.Config, error) {
	groups, err := Groups(m)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{
		MinVersion:       tls.VersionTLS12,
		CurvePreferences: groups,
	}
	if m == HybridOnly {
		// Hybrid groups exist only in TLS 1.3.
		cfg.MinVersion = tls.VersionTLS13
	}
	return cfg, nil
}

// Transport returns a clone of http.DefaultTransport (so proxy settings from
// the environment still apply) whose TLS client config follows mode m.
func Transport(m Mode) (*http.Transport, error) {
	cfg, err := ClientConfig(m)
	if err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = cfg
	tr.TLSHandshakeTimeout = 10 * time.Second
	return tr, nil
}
