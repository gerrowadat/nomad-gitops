package gitwatch

import (
	"fmt"
	"strings"

	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
)

// noP256SSHAuth wraps go-git's public-key auth so the SSH client config it
// produces offers no NIST P-256 algorithm (--git-disable-p256). go-git's own
// global override (gitssh.NewClient with a ClientConfig) replaces every field
// of the config, auth and host key callback included, so the restriction is
// applied here instead, on the config the auth method hands to go-git.
type noP256SSHAuth struct {
	*gitssh.PublicKeys
}

// newNoP256SSHAuth refuses a P-256 client key outright: disabling P-256 for
// the connection while signing with it would not mean much.
func newNoP256SSHAuth(auth *gitssh.PublicKeys) (*noP256SSHAuth, error) {
	if t := auth.Signer.PublicKey().Type(); isP256Algo(t) {
		return nil, fmt.Errorf("--git-disable-p256 is set but the SSH key is %s; use an ed25519 (or P-384) key", t)
	}
	return &noP256SSHAuth{PublicKeys: auth}, nil
}

// ClientConfig implements gitssh.AuthMethod.
func (a *noP256SSHAuth) ClientConfig() (*ssh.ClientConfig, error) {
	cfg, err := a.PublicKeys.ClientConfig()
	if err != nil {
		return nil, err
	}
	restrictSSHConfigP256(cfg)
	return cfg, nil
}

// restrictSSHConfigP256 sets cfg's key exchanges and host key algorithms to
// x/crypto/ssh's supported (non-insecure) defaults minus anything on P-256.
// The library's order is kept, so mlkem768x25519-sha256 stays first. A host
// key algorithm list already set on cfg is filtered rather than replaced.
func restrictSSHConfigP256(cfg *ssh.ClientConfig) {
	supported := ssh.SupportedAlgorithms()
	cfg.KeyExchanges = withoutP256Algos(supported.KeyExchanges)
	hostKeys := cfg.HostKeyAlgorithms
	if len(hostKeys) == 0 {
		hostKeys = supported.HostKeys
	}
	cfg.HostKeyAlgorithms = withoutP256Algos(hostKeys)
}

func isP256Algo(name string) bool {
	return strings.Contains(name, "nistp256")
}

func withoutP256Algos(algos []string) []string {
	out := make([]string, 0, len(algos))
	for _, a := range algos {
		if !isP256Algo(a) {
			out = append(out, a)
		}
	}
	return out
}

func isSSHURL(u string) bool {
	l := strings.ToLower(u)
	return strings.HasPrefix(l, "ssh://") || (!strings.Contains(l, "://") && strings.Contains(l, "@"))
}
