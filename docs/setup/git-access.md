# Git access

nomad-gitops clones the repo entirely into memory (it writes nothing to disk)
and re-fetches it on every poll interval and on each webhook. For a private
repo it needs credentials. Three cases:

## Public repo

No credentials needed:

```bash
./nomad-gitops --repo-url https://github.com/myorg/nomad-jobs.git ...
```

## Private repo over HTTPS (token)

Use a GitHub PAT, GitLab deploy token, or equivalent:

```bash
./nomad-gitops \
  --repo-url https://github.com/myorg/nomad-jobs.git \
  --git-token ghp_... \
  ...
```

or via `GIT_TOKEN`. The token **requires an `https://` repo URL** — it is
refused for a plain `http://` URL, which would send it in cleartext.
Credentials embedded in the URL (`https://user:token@host/...`) work too and are
stripped from log output, but `GIT_TOKEN` is preferred. They are likewise refused
for `http://`.

Running under Nomad, supply the token from a Nomad Variable rather than
hardcoding it in the job's `env {}` block. The example job
([`examples/nomad-gitops.hcl`](../../examples/nomad-gitops.hcl)) shows a
`template` stanza that reads `GIT_TOKEN` from `nomad/jobs/nomad-gitops`.

## Private repo over SSH (key)

```bash
./nomad-gitops \
  --repo-url git@github.com:myorg/nomad-jobs.git \
  --git-ssh-key ~/.ssh/id_ed25519 \
  ...
```

| Flag | Env | Purpose |
|---|---|---|
| `--git-ssh-key` | `GIT_SSH_KEY` | Path to the private key file |
| `--git-ssh-key-password` | `GIT_SSH_KEY_PASSWORD` | Key passphrase, if any |
| `--git-ssh-known-hosts` | `GIT_SSH_KNOWN_HOSTS` | `known_hosts` file for host-key verification (defaults to the system locations) |

Host-key verification is on by default. Point `--git-ssh-known-hosts` at a file
containing the remote's host key, or rely on the default `~/.ssh/known_hosts`
search. If no `known_hosts` file is found, the connection is refused. In a
container, mount both the key and a `known_hosts` file.

known_hosts needs only one of the remote's keys. nomad-gitops asks the server
for the key types known_hosts holds for that host, so a server offering several
(GitHub offers RSA, ECDSA and ed25519) presents the one you trust. For GitHub,
the `ssh-ed25519` line is enough; check it against GitHub's published SSH key
fingerprints rather than trusting `ssh-keyscan` output blindly. A
`@cert-authority` line works too, whatever key type the CA and the host key
use.

The host is looked up the way go-git dials it: if `~/.ssh/config` sets a
`Hostname` (and optionally `Port`) for the host in `--repo-url`, the known_hosts
entry must be for that effective host and port, since that is also what the
host key is verified against.

See [Configuration](../configuration.md) for the full flag reference.

## Disabling P-256

`--git-disable-p256` / `GIT_DISABLE_P256=true` stops nomad-gitops from using
NIST P-256 anywhere on the connection to the git remote. It is off by default,
and exists so P-256 can be turned off for git as soon as the remote (GitHub or
otherwise) no longer needs it, without waiting on a release.

- **HTTPS.** The P-256 TLS groups (`P-256`, `SecP256r1MLKEM768`) are removed
  even when `--tls-key-exchange=compat` is set. The default `hybrid-preferred`
  already leaves them out, so this only changes anything under `compat`.
- **SSH (`--git-ssh-key`).** Key exchange is limited to x/crypto/ssh's
  supported list minus `ecdh-sha2-nistp256` (so `mlkem768x25519-sha256` stays
  first, then `curve25519-sha256`), and P-256 host key algorithms are not
  accepted. A P-256 (`ecdsa-sha2-nistp256`) client key is refused at startup;
  use ed25519.
- **Host keys.** Because ECDSA P-256 host keys are no longer accepted, the
  known_hosts entry for the remote must be one of its other keys. For GitHub
  that is its `ssh-ed25519` key, checked against GitHub's published
  fingerprints. If known_hosts
  has only P-256 keys for the remote, the fetch fails with an error saying so.
- **SSH agent.** Without `--git-ssh-key`, go-git builds the SSH client config
  itself and the restriction cannot be applied; a warning is logged.

A refused connection shows up in `nomad_gitops_git_fetch_errors_total` and in
the fetch error log.
