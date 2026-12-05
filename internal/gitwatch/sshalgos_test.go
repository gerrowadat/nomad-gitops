package gitwatch

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"

	"github.com/gerrowadat/nomad-gitops/internal/config"
)

func assertNoP256(t *testing.T, what string, algos []string) {
	t.Helper()
	if len(algos) == 0 {
		t.Fatalf("%s is empty", what)
	}
	for _, a := range algos {
		if strings.Contains(a, "nistp256") {
			t.Errorf("%s contains %s", what, a)
		}
	}
}

func TestRestrictSSHConfigP256(t *testing.T) {
	cfg := &ssh.ClientConfig{}
	restrictSSHConfigP256(cfg)
	assertNoP256(t, "KeyExchanges", cfg.KeyExchanges)
	assertNoP256(t, "HostKeyAlgorithms", cfg.HostKeyAlgorithms)
	if cfg.KeyExchanges[0] != ssh.KeyExchangeMLKEM768X25519 {
		t.Errorf("first key exchange = %s, want %s", cfg.KeyExchanges[0], ssh.KeyExchangeMLKEM768X25519)
	}
	if !slices.Contains(cfg.HostKeyAlgorithms, ssh.KeyAlgoED25519) {
		t.Error("ed25519 host keys dropped")
	}
}

func TestRestrictSSHConfigP256_FiltersExistingHostKeyList(t *testing.T) {
	cfg := &ssh.ClientConfig{HostKeyAlgorithms: []string{ssh.KeyAlgoECDSA256, ssh.KeyAlgoED25519}}
	restrictSSHConfigP256(cfg)
	if !slices.Equal(cfg.HostKeyAlgorithms, []string{ssh.KeyAlgoED25519}) {
		t.Errorf("HostKeyAlgorithms = %v, want only ed25519", cfg.HostKeyAlgorithms)
	}
}

func TestIsSSHURL(t *testing.T) {
	for u, want := range map[string]bool{
		"git@github.com:o/r.git":         true,
		"ssh://git@github.com/o/r.git":   true,
		"https://github.com/o/r.git":     false,
		"https://user@github.com/o/r.gt": false,
		"git.example:org/jobs.git":       true,
		"/srv/git/jobs.git":              false,
		"file:///srv/git/jobs.git":       false,
	} {
		if got := isSSHURL(u); got != want {
			t.Errorf("isSSHURL(%q) = %v, want %v", u, got, want)
		}
	}
}

// writeKey writes k as an OpenSSH private key file and returns its path.
func writeKey(t *testing.T, k crypto.PrivateKey) string {
	t.Helper()
	block, err := ssh.MarshalPrivateKey(k, "")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "id")
	if err := os.WriteFile(p, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// sshFixture returns a config with an SSH key of the given kind and a
// known_hosts file trusting hostKey for "git.example".
func sshFixture(t *testing.T, clientKey crypto.PrivateKey, hostKey ssh.PublicKey, disable bool) *config.Config {
	t.Helper()
	kh := filepath.Join(t.TempDir(), "known_hosts")
	line := "git.example " + string(ssh.MarshalAuthorizedKey(hostKey))
	if err := os.WriteFile(kh, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	return &config.Config{
		RepoURL:              "git@git.example:o/r.git",
		GitSSHKeyPath:        writeKey(t, clientKey),
		GitSSHKnownHostsFile: kh,
		GitDisableP256:       disable,
	}
}

func newEd25519(t *testing.T) (ed25519.PrivateKey, ssh.Signer) {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return k, s
}

func newECDSA(t *testing.T, c elliptic.Curve) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(c, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestBuildAuth_DisableP256WrapsSSHAuth(t *testing.T) {
	clientKey, _ := newEd25519(t)
	_, host := newEd25519(t)
	w := &Watcher{cfg: sshFixture(t, clientKey, host.PublicKey(), true)}
	auth, err := w.buildAuth()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, ok := auth.(*noP256SSHAuth)
	if !ok {
		t.Fatalf("auth is %T, want *noP256SSHAuth", auth)
	}
	// Still a go-git SSH auth method, so go-git accepts it.
	var _ gitssh.AuthMethod = wrapped
	cfg, err := wrapped.ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	assertNoP256(t, "KeyExchanges", cfg.KeyExchanges)
	assertNoP256(t, "HostKeyAlgorithms", cfg.HostKeyAlgorithms)
	if cfg.HostKeyCallback == nil || len(cfg.Auth) == 0 || cfg.User != "git" {
		t.Error("wrapping lost the host key callback, auth or user")
	}
}

func TestBuildAuth_WithoutFlagUnchanged(t *testing.T) {
	clientKey, _ := newEd25519(t)
	_, host := newEd25519(t)
	w := &Watcher{cfg: sshFixture(t, clientKey, host.PublicKey(), false)}
	auth, err := w.buildAuth()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := auth.(*gitssh.PublicKeys); !ok {
		t.Fatalf("auth is %T, want *gitssh.PublicKeys", auth)
	}
}

func TestBuildAuth_DisableP256RefusesP256ClientKey(t *testing.T) {
	_, host := newEd25519(t)
	w := &Watcher{cfg: sshFixture(t, newECDSA(t, elliptic.P256()), host.PublicKey(), true)}
	if _, err := w.buildAuth(); err == nil || !strings.Contains(err.Error(), "nistp256") {
		t.Fatalf("want a P-256 key error, got %v", err)
	}
}

func TestBuildAuth_DisableP256AcceptsP384ClientKey(t *testing.T) {
	_, host := newEd25519(t)
	w := &Watcher{cfg: sshFixture(t, newECDSA(t, elliptic.P384()), host.PublicKey(), true)}
	if _, err := w.buildAuth(); err != nil {
		t.Fatal(err)
	}
}

// sshHandshake runs a client handshake using the auth's ClientConfig against
// an in-process server restricted to kex, and returns the client error.
func sshHandshake(t *testing.T, cfg *config.Config, hostSigner ssh.Signer, kex []string, extraHostKeys ...ssh.Signer) error {
	t.Helper()
	w := &Watcher{cfg: cfg}
	auth, err := w.buildAuth()
	if err != nil {
		t.Fatal(err)
	}
	clientCfg, err := auth.(gitssh.AuthMethod).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}

	srvCfg := &ssh.ServerConfig{
		Config:            ssh.Config{KeyExchanges: kex},
		PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil },
	}
	srvCfg.AddHostKey(hostSigner)
	for _, k := range extraHostKeys {
		srvCfg.AddHostKey(k)
	}

	// A real loopback socket rather than net.Pipe: both ends send their
	// version banner at once, which deadlocks on an unbuffered pipe.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		sConn, err := ln.Accept()
		if err != nil {
			return
		}
		_, _, _, _ = ssh.NewServerConn(sConn, srvCfg)
		sConn.Close()
	}()
	cConn, err := net.DialTimeout("tcp", ln.Addr().String(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cConn.Close() })
	_ = cConn.SetDeadline(time.Now().Add(10 * time.Second))
	c, _, _, err := ssh.NewClientConn(cConn, "git.example:22", clientCfg)
	if err == nil {
		c.Close()
	}
	return err
}

func TestSSHHandshake_DisableP256(t *testing.T) {
	clientKey, _ := newEd25519(t)
	_, hostSigner := newEd25519(t)
	cfg := sshFixture(t, clientKey, hostSigner.PublicKey(), true)

	if err := sshHandshake(t, cfg, hostSigner, []string{ssh.KeyExchangeECDHP256}); err == nil {
		t.Error("negotiated ecdh-sha2-nistp256 with --git-disable-p256 set")
	}
	if err := sshHandshake(t, cfg, hostSigner, []string{ssh.KeyExchangeMLKEM768X25519}); err != nil {
		t.Errorf("mlkem768x25519 handshake failed: %v", err)
	}

	cfg.GitDisableP256 = false
	if err := sshHandshake(t, cfg, hostSigner, []string{ssh.KeyExchangeECDHP256}); err != nil {
		t.Errorf("without the flag a P-256-only server should still work: %v", err)
	}
}

func signerFor(t *testing.T, k crypto.Signer) ssh.Signer {
	t.Helper()
	s, err := ssh.NewSignerFromSigner(k)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A server offering several host keys (as GitHub does: RSA, ECDSA P-256,
// ed25519) must be verified against whichever of them known_hosts trusts.
// The host key algorithm list has to follow known_hosts, not x/crypto's
// supported order, which prefers RSA over P-384 and ed25519.
func TestSSHHandshake_DisableP256PicksTrustedHostKey(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaHost := signerFor(t, rsaKey)
	p256Host := signerFor(t, newECDSA(t, elliptic.P256()))
	p384Host := signerFor(t, newECDSA(t, elliptic.P384()))
	_, edHost := newEd25519(t)
	clientKey, _ := newEd25519(t)

	for name, trusted := range map[string]ssh.Signer{"ed25519": edHost, "p384": p384Host} {
		t.Run(name, func(t *testing.T) {
			cfg := sshFixture(t, clientKey, trusted.PublicKey(), true)
			// The trusted key is offered alongside RSA and P-256 ones.
			err := sshHandshake(t, cfg, rsaHost, []string{ssh.KeyExchangeMLKEM768X25519}, p256Host, trusted)
			if err != nil {
				t.Fatalf("handshake with %s trusted in known_hosts failed: %v", name, err)
			}
		})
	}
}

// known_hosts holding only P-256 keys for the remote is reported clearly
// rather than surfacing as an opaque key mismatch.
func TestNoP256Auth_OnlyP256HostKeyTrusted(t *testing.T) {
	clientKey, _ := newEd25519(t)
	p256Host := signerFor(t, newECDSA(t, elliptic.P256()))
	w := &Watcher{cfg: sshFixture(t, clientKey, p256Host.PublicKey(), true)}
	auth, err := w.buildAuth()
	if err != nil {
		t.Fatal(err)
	}
	_, err = auth.(gitssh.AuthMethod).ClientConfig()
	if err == nil || !strings.Contains(err.Error(), "only has P-256 host keys") {
		t.Fatalf("want a P-256-only known_hosts error, got %v", err)
	}
}

// Without --git-disable-p256 the host key algorithms must also follow
// known_hosts. x/crypto's default order asks for ECDSA P-256 first, so a
// server offering P-256 and ed25519 keys (as GitHub does) used to present the
// P-256 one and fail against a known_hosts holding only the ed25519 line.
func TestSSHHandshake_PicksTrustedHostKeyWithoutFlag(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	rsaHost := signerFor(t, rsaKey)
	p256Host := signerFor(t, newECDSA(t, elliptic.P256()))
	p384Host := signerFor(t, newECDSA(t, elliptic.P384()))
	_, edHost := newEd25519(t)
	clientKey, _ := newEd25519(t)

	for name, trusted := range map[string]ssh.Signer{"ed25519": edHost, "p384": p384Host, "rsa": rsaHost, "p256": p256Host} {
		t.Run(name, func(t *testing.T) {
			cfg := sshFixture(t, clientKey, trusted.PublicKey(), false)
			err := sshHandshake(t, cfg, p256Host, []string{ssh.KeyExchangeMLKEM768X25519}, rsaHost, p384Host, edHost)
			if err != nil {
				t.Fatalf("handshake with %s trusted in known_hosts failed: %v", name, err)
			}
		})
	}
}

func TestSetSSHHostKeyCallback_SetsAlgorithmsFromKnownHosts(t *testing.T) {
	clientKey, _ := newEd25519(t)
	_, edHost := newEd25519(t)
	w := &Watcher{cfg: sshFixture(t, clientKey, edHost.PublicKey(), false)}
	auth, err := w.buildAuth()
	if err != nil {
		t.Fatal(err)
	}
	pk := auth.(*gitssh.PublicKeys)
	if !slices.Equal(pk.HostKeyAlgorithms, []string{ssh.KeyAlgoED25519}) {
		t.Errorf("HostKeyAlgorithms = %v, want [%s]", pk.HostKeyAlgorithms, ssh.KeyAlgoED25519)
	}
}

func TestSetSSHHostKeyCallback_UnknownHostLeavesDefaults(t *testing.T) {
	clientKey, _ := newEd25519(t)
	_, edHost := newEd25519(t)
	cfg := sshFixture(t, clientKey, edHost.PublicKey(), false)
	cfg.RepoURL = "git@other.example:o/r.git"
	w := &Watcher{cfg: cfg}
	auth, err := w.buildAuth()
	if err != nil {
		t.Fatal(err)
	}
	if got := auth.(*gitssh.PublicKeys).HostKeyAlgorithms; len(got) != 0 {
		t.Errorf("HostKeyAlgorithms = %v for a host known_hosts does not list, want none", got)
	}
}

func TestSSHHostWithPort(t *testing.T) {
	for u, want := range map[string]string{
		"git@github.com:o/r.git":               "github.com:22",
		"github.com:o/r.git":                   "github.com:22",
		"ssh://git@git.example:2222/o/r.git":   "git.example:2222",
		"ssh://git@[2001:db8::1]:2222/o/r.git": "[2001:db8::1]:2222",
	} {
		got, ok := sshHostWithPort(u)
		if !ok || got != want {
			t.Errorf("sshHostWithPort(%q) = %q, %v; want %q", u, got, ok, want)
		}
	}
	if _, ok := sshHostWithPort("https://github.com/o/r.git"); ok {
		t.Error("https URL reported as SSH")
	}
}
