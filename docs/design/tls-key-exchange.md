# Design: outbound TLS key exchange

**Status**: implemented in v1.3.0. Adds `--tls-key-exchange` /
`TLS_KEY_EXCHANGE`, default `hybrid-preferred`, and `--git-disable-p256`.

## Problem

nomad-gitops makes two kinds of outbound TLS connection: to the Nomad API (when
`--nomad-addr` is `https://`) and to the git remote (when `--repo-url` is
`https://`). Both carry credentials: the Nomad ACL token, and the git token if
one is set. Traffic recorded today can be decrypted later if the key exchange
is broken later ("harvest now, decrypt later"), so the key exchange should be
post-quantum where the peer supports it.

Separately, NIST P-256 is treated here as weak and being phased out, so it
should not be offered by default, in either its classical form or as the
classical half of a hybrid.

## What shipped

A small package, `internal/tlspolicy`, builds the `*tls.Config` for both
clients. Three modes:

| Mode | Groups offered | Min TLS |
|------|----------------|---------|
| `hybrid-preferred` (default) | `X25519MLKEM768`, `SecP384r1MLKEM1024`, `X25519`, `P-384` | 1.2 |
| `hybrid-only` | `X25519MLKEM768`, `SecP384r1MLKEM1024` | 1.3 |
| `compat` | the above plus `SecP256r1MLKEM768`, `P-256` | 1.2 |

- **Nomad API.** `nomadapi.NewClient` only applies its own TLS setup
  (`NOMAD_CACERT`, `NOMAD_CLIENT_CERT`, `NOMAD_TLS_SERVER_NAME`, ...) when it
  builds the HTTP client itself. nomad-gitops now supplies the client, so it
  calls `nomadapi.ConfigureTLS` itself and keeps nomadapi's HTTP/1-only and
  10s handshake timeout defaults. Any address whose parsed scheme is `unix`
  (`unix:///path` or `unix:/path`) is left to nomadapi, which detects a socket
  the same way; supplying a client would bypass its socket dialer.
- **git over https.** go-git has no per-clone transport option, only the
  process-wide protocol table, so the watcher installs its own client there
  for both `https` and `http`: go-git follows an `http://` to `https://`
  redirect with the client it started on, so the `http` entry needs the
  policy too. go-git clones the transport when an endpoint needs its own CA
  bundle or client certificate, so the policy carries over.

## Decisions

**Policy is a set, not an order.** Since Go 1.24, `tls.Config.CurvePreferences`
order is ignored; Go picks from the list by its own internal preference, which
already ranks the hybrids first. The only lever is which groups are offered.
That is why "prefer hybrid" is expressed as "offer hybrids plus a short
classical fallback" rather than as an ordering.

**P-256 out by default, including `SecP256r1MLKEM768`.** The hybrid's ML-KEM
half would still protect against a future quantum attacker, but the point of
the default is to stop depending on P-256 at all. `X25519MLKEM768` and
`SecP384r1MLKEM1024` cover the same peers in practice. `compat` brings both
P-256 groups back for endpoints that cannot be fixed yet.

**P-521 is not offered.** Every peer that supports P-521 also supports P-384
or X25519 in practice; offering fewer groups keeps the policy easy to reason
about.

**`hybrid-preferred` rather than `hybrid-only` as default.** Plenty of Nomad
clusters and git servers sit behind proxies or load balancers that do not yet
speak ML-KEM. Failing closed by default would break those deployments on
upgrade for no change in what nomad-gitops does. `hybrid-only` is there for
operators who have confirmed their endpoints support a hybrid group and want
to enforce it.

**No handshake metric.** A counter of negotiated groups was tried and dropped
before release. The only hook that works with both nomadapi and go-git is
`tls.Config.VerifyConnection`, which runs at server certificate verification,
before the handshake has finished, so it would also count handshakes that
fail afterwards. The alternatives do not fit: `httptrace.TLSHandshakeDone`
needs a RoundTripper wrapper, and both libraries type-assert
`*http.Transport`; a custom `DialTLSContext` is skipped by net/http whenever a
proxy is in use. Failed handshakes still show up in
`nomad_gitops_api_errors_total` and `nomad_gitops_git_fetch_errors_total`.

**Pure `MLKEM1024` is not offered.** The modes are about hybrid key exchange:
if ML-KEM turns out to be weak, the classical half still holds.

## `--git-disable-p256`

A separate, opt-in switch for the git remote only, so P-256 can be turned off
for GitHub (or any other remote) once it no longer needs it, regardless of
`--tls-key-exchange` and without a new release.

- Over https it removes the P-256 groups from the git transport, which only
  matters under `compat`.
- Over SSH it wraps go-git's public-key auth method and restricts the
  `ssh.ClientConfig` it returns: key exchanges and host key algorithms become
  x/crypto/ssh's supported lists minus anything on `nistp256`, keeping the
  library's order. go-git's own hook for this (`gitssh.NewClient` with an
  override config) copies every field of the override, auth and host key
  callback included, so it cannot be used to change just the algorithms.
- The host key algorithms come from the known_hosts entries for the remote
  (via `knownhosts.HostKeyDB`, as go-git does when it builds the callback
  itself), then P-256 is filtered out. Falling back to x/crypto's supported
  list instead would prefer RSA over P-384 and ed25519, and a server offering
  several host keys would present one known_hosts does not trust. The same
  known_hosts detection now applies without the flag too, since the default
  order (P-256 first) had the same problem.
- A P-256 client key is refused at startup rather than silently used.
- SSH-agent auth is not covered: go-git builds that config internally.

It is off by default because GitHub, like most hosts, still offers an ECDSA
P-256 host key, and many existing known_hosts files pin only that one;
turning it on requires an ed25519 entry.

## Not covered

- **git over SSH by default.** `golang.org/x/crypto/ssh` already prefers
  `mlkem768x25519-sha256` key exchange, but still allows
  `ecdh-sha2-nistp256` and P-256 host keys. `--tls-key-exchange` does not
  change that; `--git-disable-p256` (below) does.
- **The HTTP listener.** nomad-gitops serves plain HTTP; TLS termination for
  `/`, `/api/` and `/webhook` is left to whatever fronts it.
- **Certificate signature algorithms.** Go does not expose a client-side
  setting for these. A server certificate with a P-256 key still verifies;
  the flag governs key exchange only.
