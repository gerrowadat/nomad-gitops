package gitwatch

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/transport"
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

// newNoP256SSHAuth wraps auth for --git-disable-p256. A P-256 client key is
// refused outright: disabling P-256 for the connection while signing with it
// would not mean much.
func newNoP256SSHAuth(auth *gitssh.PublicKeys) (*noP256SSHAuth, error) {
	if t := auth.Signer.PublicKey().Type(); isP256Algo(t) {
		return nil, fmt.Errorf("--git-disable-p256 is set but the SSH key is %s; use an ed25519 (or P-384) key", t)
	}
	return &noP256SSHAuth{PublicKeys: auth}, nil
}

// ClientConfig implements gitssh.AuthMethod. The host key algorithms arrive
// already narrowed to what known_hosts holds for the remote (see
// setSSHHostKeyCallback); this only removes P-256 from them.
func (a *noP256SSHAuth) ClientConfig() (*ssh.ClientConfig, error) {
	cfg, err := a.PublicKeys.ClientConfig()
	if err != nil {
		return nil, err
	}
	if trusted := cfg.HostKeyAlgorithms; len(trusted) > 0 && len(withoutP256Algos(trusted)) == 0 {
		return nil, fmt.Errorf("--git-disable-p256 is set but known_hosts only has P-256 host keys for the remote; add its ed25519 key (ssh-keyscan -t ed25519 <host>)")
	}
	restrictSSHConfigP256(cfg)
	return cfg, nil
}

// sshHostWithPort returns the host:port go-git dials for an SSH repo URL, as
// known_hosts lookups expect it (port 22 when none is given). ok is false for
// a URL that is not SSH. An ssh_config HostName or Port override for the host
// is not applied, so with one the lookup may find nothing and x/crypto's
// default host key order is used.
func sshHostWithPort(repoURL string) (string, bool) {
	ep, err := transport.NewEndpoint(repoURL)
	if err != nil || ep.Protocol != "ssh" {
		return "", false
	}
	port := ep.Port
	if port <= 0 {
		port = gitssh.DefaultPort
	}
	// go-git keeps the brackets on an IPv6 host; JoinHostPort adds its own.
	return net.JoinHostPort(strings.Trim(ep.Host, "[]"), strconv.Itoa(port)), true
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

// isSSHURL reports whether go-git would fetch u over SSH, including the
// SCP-like forms with and without a user (git@host:path, host:path).
func isSSHURL(u string) bool {
	ep, err := transport.NewEndpoint(u)
	return err == nil && ep.Protocol == "ssh"
}
