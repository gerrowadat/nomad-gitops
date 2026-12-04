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

	// knownHosts and hostWithPort let ClientConfig offer only the host key
	// algorithms known_hosts can verify for the remote. Without that the
	// list falls back to x/crypto's supported order, which prefers RSA over
	// P-384 and ed25519: a server offering several keys (GitHub offers RSA,
	// P-256 and ed25519) would then present one known_hosts does not trust.
	// go-git does this detection itself only when it builds the host key
	// callback; nomad-gitops always supplies one. nil when no known_hosts
	// file could be read.
	knownHosts   *knownhosts.HostKeyDB
	hostWithPort string
}

// newNoP256SSHAuth wraps auth for --git-disable-p256. knownHostsFile is
// --git-ssh-known-hosts (empty for the default locations) and repoURL
// identifies the remote whose known_hosts entries decide the host key
// algorithms. A P-256 client key is refused outright: disabling P-256 for the
// connection while signing with it would not mean much.
func newNoP256SSHAuth(auth *gitssh.PublicKeys, knownHostsFile, repoURL string) (*noP256SSHAuth, error) {
	if t := auth.Signer.PublicKey().Type(); isP256Algo(t) {
		return nil, fmt.Errorf("--git-disable-p256 is set but the SSH key is %s; use an ed25519 (or P-384) key", t)
	}
	a := &noP256SSHAuth{PublicKeys: auth}

	var files []string
	if knownHostsFile != "" {
		files = []string{knownHostsFile}
	}
	db, err := gitssh.NewKnownHostsDb(files...)
	if err != nil {
		if knownHostsFile != "" {
			return nil, fmt.Errorf("loading known_hosts from %s: %w", knownHostsFile, err)
		}
		// No default known_hosts: setSSHHostKeyCallback has already warned
		// that verification is off, and there is nothing to detect from.
		return a, nil
	}
	ep, err := transport.NewEndpoint(repoURL)
	if err != nil {
		return nil, fmt.Errorf("parsing repo URL: %w", err)
	}
	port := ep.Port
	if port <= 0 {
		port = gitssh.DefaultPort
	}
	a.knownHosts = db
	a.hostWithPort = net.JoinHostPort(ep.Host, strconv.Itoa(port))
	// Verify with the same database the algorithms come from.
	auth.HostKeyCallback = db.HostKeyCallback()
	return a, nil
}

// ClientConfig implements gitssh.AuthMethod.
func (a *noP256SSHAuth) ClientConfig() (*ssh.ClientConfig, error) {
	cfg, err := a.PublicKeys.ClientConfig()
	if err != nil {
		return nil, err
	}
	if a.knownHosts != nil {
		if trusted := a.knownHosts.HostKeyAlgorithms(a.hostWithPort); len(trusted) > 0 {
			usable := withoutP256Algos(trusted)
			if len(usable) == 0 {
				return nil, fmt.Errorf("--git-disable-p256 is set but known_hosts only has P-256 host keys for %s; add its ed25519 key (ssh-keyscan -t ed25519 <host>)", a.hostWithPort)
			}
			cfg.HostKeyAlgorithms = usable
		}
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

// isSSHURL reports whether go-git would fetch u over SSH, including the
// SCP-like forms with and without a user (git@host:path, host:path).
func isSSHURL(u string) bool {
	ep, err := transport.NewEndpoint(u)
	return err == nil && ep.Protocol == "ssh"
}
