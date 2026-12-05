package gitwatch

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/transport"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/skeema/knownhosts"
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
		return nil, fmt.Errorf("--git-disable-p256 is set but known_hosts only has P-256 host keys for the remote; add its ed25519 key, verifying the fingerprint through a trusted channel")
	}
	restrictSSHConfigP256(cfg)
	return cfg, nil
}

// trustedHostKeyAlgorithms returns the host key algorithms known_hosts can
// verify for hostWithPort, in known_hosts order, or nil if it has no entry.
// A plain key contributes its own type (RSA as rsa-sha2-512, rsa-sha2-256,
// ssh-rsa). A @cert-authority entry contributes every supported certificate
// algorithm: the CA's key type says nothing about the host key it signed (an
// ed25519 CA can sign an RSA host certificate), so knownhosts.HostKeyAlgorithms,
// which maps the CA's own type to a certificate algorithm, is not used here.
func trustedHostKeyAlgorithms(db *knownhosts.HostKeyDB, hostWithPort string) []string {
	var algos []string
	seen := map[string]bool{}
	add := func(a string) {
		if !seen[a] {
			seen[a] = true
			algos = append(algos, a)
		}
	}
	for _, k := range db.HostKeys(hostWithPort) {
		if k.Cert {
			for _, a := range ssh.SupportedAlgorithms().HostKeys {
				if strings.Contains(a, "-cert-v01@openssh.com") {
					add(a)
				}
			}
			continue
		}
		if t := k.Type(); t == ssh.KeyAlgoRSA {
			add(ssh.KeyAlgoRSASHA512)
			add(ssh.KeyAlgoRSASHA256)
			add(ssh.KeyAlgoRSA)
		} else {
			add(t)
		}
	}
	return algos
}

// sshHostWithPort returns the host:port go-git dials, and verifies the host
// key against, for an SSH repo URL. It mirrors go-git's getHostWithPort: an
// ssh_config Hostname for the URL's host (via gitssh.DefaultSSHConfig)
// replaces the host, together with any Port set there; otherwise the URL's
// host and port, defaulting to 22. ok is false for a URL that is not SSH.
func sshHostWithPort(repoURL string) (string, bool) {
	ep, err := transport.NewEndpoint(repoURL)
	if err != nil || ep.Protocol != "ssh" {
		return "", false
	}
	host, port := ep.Host, ep.Port
	if c := gitssh.DefaultSSHConfig; c != nil {
		if h := c.Get(ep.Host, "Hostname"); h != "" {
			host = h
			if p, err := strconv.Atoi(c.Get(ep.Host, "Port")); err == nil {
				port = p
			}
			return net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)), true
		}
	}
	if port <= 0 {
		port = gitssh.DefaultPort
	}
	// go-git keeps the brackets on an IPv6 host; JoinHostPort adds its own.
	return net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port)), true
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
