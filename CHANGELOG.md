# Changelog

> **The project was renamed from `nomad-botherer` to `nomad-gitops` in v1.0.0.**
> Changelog entries for v0.9.1 and earlier keep the old name and the old
> `nomad_botherer_*` metric names, because that is what those releases actually
> shipped.

## v1.3.1 — 2026-12-23

Security and bug-fix patch release. Rebuilds on Go 1.27.5 to clear known
standard library vulnerabilities, and fixes commit tracking after a force-push,
credentials in logs, and gaps in redaction. Verified against Nomad 1.9.7,
1.10.5, 1.11.3, 2.0.7 and 2.1.1 (full regression suite, each version).

**Upgrade note.** A repo URL with credentials in it over plain `http://` is now
refused at startup, as `--git-token` over `http://` already was. Move such a
deployment to `https://` or SSH before upgrading.

### Changed

- **`--redact-secrets` covers more fields:** command `args`, names such as
  `api-key`, `signing_key`, `database_url`, `dsn` and `auth`, and any value
  holding a URL with a password in it.

### Fixed

- **A force-pushed branch no longer reports the old commit against the new
  files.** When a pull could not fast-forward, the fallback re-clone recorded
  the previous clone's HEAD until the next pull. During that window the check
  that holds pre-existing drift (see `--apply-existing-drift`) could not find
  the parent version, and let the drift through.
- **Credentials in the repo URL are no longer logged.** They appeared in the
  clone log lines and in clone errors.
- **The warning for a missing `known_hosts` file is correct.** It said SSH host
  key verification was disabled; the connection is in fact refused.

### Security

- **Go 1.27.5 and `golang.org/x/net` v0.64.0.** Go 1.27.4, which v1.3.0 was
  built with, has known vulnerabilities in the standard library.
  `govulncheck` reports four as reachable from nomad-gitops: CVE-2026-97044,
  CVE-2026-97047, CVE-2026-97050 and CVE-2026-97053. `golang.org/x/crypto`
  moves to v0.61.0 alongside.

## v1.3.0 — 2026-12-06

Outbound connections prefer hybrid post-quantum key exchange, and NIST P-256
is no longer offered by default. Also fixes SSH host-key verification against
servers that offer several host keys (GitHub among them). Verified against
Nomad 1.9.7, 1.10.5, 1.11.3, 2.0.7 and 2.1.1 (full regression suite, each
version); 2.1.x is newly in the matrix.

**Upgrade note.** This release changes an existing default in a way that can
stop a deployment connecting: a Nomad API or git endpoint
(or a TLS-terminating proxy in front of one) that supports only P-256 for key
exchange now fails the TLS handshake. Most do not: anything offering X25519 or
P-384 is unaffected. If yours does, set `--tls-key-exchange=compat` until the
endpoint is fixed. Everything else is additive or a bug fix.

### Changed

- **Outbound TLS prefers hybrid post-quantum key exchange and no longer offers
  P-256.** New flag `--tls-key-exchange` / `TLS_KEY_EXCHANGE`, applied to the
  Nomad API client and to git over `http(s)://`. The default,
  `hybrid-preferred`, offers `X25519MLKEM768` and `SecP384r1MLKEM1024` with
  classical `X25519` and `P-384` as fallback. `hybrid-only` requires a hybrid
  group (and TLS 1.3); `compat` adds the P-256 groups back. **A Nomad or git
  endpoint that supports only P-256 for key exchange now fails the
  handshake**; enable X25519 or P-384 on it, or set
  `--tls-key-exchange=compat`. See `docs/design/tls-key-exchange.md`.

### Added

- **`--git-disable-p256` / `GIT_DISABLE_P256`** (off by default) keeps P-256
  off the connection to the git remote: the P-256 TLS groups are dropped even
  under `compat`, and over SSH with `--git-ssh-key`, `ecdh-sha2-nistp256` key
  exchange and P-256 host keys are refused, as is a P-256 client key. The
  remote's known_hosts entry must then be ed25519, RSA or P-384. See
  `docs/setup/git-access.md`.

### Fixed

- **SSH fetches no longer fail with `knownhosts: key mismatch` when known_hosts
  holds only some of the remote's host keys.** With `--git-ssh-key`, the client
  asked for host keys in x/crypto's default order (ECDSA P-256 first), so a
  server offering several keys (GitHub offers RSA, ECDSA P-256 and ed25519)
  presented one that a known_hosts file with only the ed25519 line could not
  verify. nomad-gitops now asks for the key types known_hosts holds for the
  remote (every certificate type for a `@cert-authority` entry), looking the
  host up after any `~/.ssh/config` `Hostname`/`Port` override, as go-git
  does when it dials.

## v1.2.1 — 2026-11-19

Dependency and security-scan patch release. No functional or Nomad-facing
changes.

### Changed

- Go toolchain to 1.27.4 (builder image `golang:1.27.4-alpine`), and
  `golang.org/x/net` 0.58.0 → 0.63.0, clearing the open Trivy image-scan
  findings.
- `golang.org/x/crypto` 0.57.0 → 0.59.0.
- `github.com/prometheus/client_golang` 1.24.1 → 1.25.0.
- CI: govulncheck SARIF stacks are deduplicated before upload, so the
  code-scanning upload no longer fails.

> Recorded retrospectively: v1.2.1 was tagged without a CHANGELOG entry.
> Reconstructed from the Git history of the tag and its GitHub release notes.
> It was not separately verified against the Nomad version matrix — it is
> dependency-only, with no Nomad-facing change. v1.3.0 above supersedes it.

## v1.2.0 — 2026-10-16

Adds freezes: a temporary, per-job hold on applying changes, set without
editing Git. Everything is additive and all existing defaults are unchanged —
a deployment that sets no freeze records behaves exactly as v1.1.2 did. The
minor bump reflects the new mechanism, its six flags, three endpoints, nine
metrics and seven alerts. Verified against Nomad 1.9.7, 1.10.5, 1.11.3 and
2.0.7 (full regression suite, each version).

### Added

- **Freezes: temporarily pause applies for one job, without editing Git.**
  A freeze is a short-lived, per-job hold on nomad-gitops's authority to write
  to that job — for an incident, a hand-fix, or a dependency outage, where a
  commit and a review round-trip is too slow and would leave `main`
  misrepresenting intent. It holds `REGISTER`, `DEREGISTER` and nomad-gitops's
  own active rollback; drift detection, `/diffs`, `/healthz`, the drift metrics
  and the drift alerts are all unaffected. Nomad's own `auto_revert` is outside
  nomad-gitops's control and still fires.

  The record lives in a **Nomad Variable** (default prefix
  `nomad/jobs/gitops/freezes`), not in the process and not in the repo, so it
  survives a restart and two replicas agree about it. Flat string items mean
  `nomad var put` is enough:

  ```
  nomad var put nomad/jobs/gitops/freezes/api-server \
    reason='INC-4412: fixing the migration by hand' \
    expires_at='2026-10-15T18:00:00Z'
  ```

  `reason` is required. `expires_at` is optional — an indefinite freeze is
  allowed but alerts permanently, because the likeliest thing to go wrong with
  a freeze is that somebody forgets it. An expired record stops holding
  anything but is deliberately *not* deleted: it is the only record of why the
  job was frozen, and it is alerted on until purged.

  This does not weaken the rule that Git decides what is managed and under
  which policy. A freeze is **deny-only** — it can only make nomad-gitops do
  less than Git asks, never select a job or widen a policy — which is what lets
  it live outside Git. The invariant is now stated precisely in
  [Design philosophy](docs/philosophy.md): Git is the only input that can
  *grant* write authority; others may withhold it.

  Reading freezes needs no new flag. Six flags configure the rest:
  `--freeze-variable-prefix` (empty disables the feature),
  `--freeze-max-staleness` (default `5m`), `--freeze-fail-open`,
  `--enable-freeze-api`, `--freeze-default-ttl`, and
  `--freeze-expired-retention`. See [Freezing a job](docs/freezing.md) and
  [Configuration](docs/configuration.md).

- **`GET /api/v1/freezes`, and gated write endpoints.** Reading freeze records
  and the freeze store's health is always available with `--api-key`.
  `POST`/`DELETE /api/v1/freezes/{job}` set and clear a freeze, behind
  `--enable-freeze-api` on top of the key — they are the only endpoints that
  change cluster-visible state, so they are off by default and return **501**
  naming the flag. Writes are CAS-protected on the record's last-read
  `ModifyIndex` and retried once on conflict. See
  [JSON API](docs/json-api.md#freezes).

- **`blocked_frozen` apply action and the `HELD` update status.** A job frozen
  when drift is detected produces no update at all; its diff reports
  `blocked_frozen`, with the reason and expiry in `apply_detail`. A freeze that
  lands in the window between detection and apply marks the queued update
  `HELD` — terminal, like `FAILED`, and not counted as a failure, so the next
  cycle after the thaw re-derives the intent.

- **Freeze metrics, recording rules, and alerts.** Nine new metrics
  (`nomad_gitops_frozen_jobs`, `nomad_gitops_job_frozen`,
  `nomad_gitops_job_freeze_created_timestamp_seconds`,
  `nomad_gitops_job_freeze_expires_timestamp_seconds`,
  `nomad_gitops_freeze_records`,
  `nomad_gitops_freeze_store_last_read_timestamp_seconds`,
  `nomad_gitops_freeze_store_errors_total`,
  `nomad_gitops_applies_held_by_freeze_total`, and
  `nomad_gitops_oldest_pending_update_age_seconds`), five recording rules, and
  six alerts covering long-lived freezes, indefinite freezes,
  expired-but-uncleared records, malformed records, and an unreadable or stale
  freeze store. The freeze alerts are **additive**: the drift alerts keep
  firing for a frozen job. See [Monitoring](docs/monitoring.md#freezes).

- **`NomadGitopsUpdatesNotDraining` alert.**
  `nomad_gitops_job_updates_pending` has existed since the apply path shipped
  with nothing alerting on it, so an update queue that stopped draining was
  invisible unless someone loaded the console. The console now also shows the
  age of the oldest pending update, which is what distinguishes a busy applier
  from a stuck one. Not freeze-specific. See
  [`monitoring/alerts.yml`](monitoring/alerts.yml).

- **The console reports anything paused or hanging.** Frozen jobs (with the
  reason, how long, and how long left), expired freeze records left behind
  (with the `nomad var purge` command), an unreadable or stale freeze store,
  and the age of the oldest pending update. A cluster with nothing frozen looks
  exactly as it did before.

### Notes

- **Nomad Variables ACL policy required for freezes, but upgrades are not
  broken without it.** A workload identity's *implicit* Variable access covers
  only `nomad/jobs/<job-id>/<group>/<task>`, which the freeze prefix does not
  match, so an explicit `variables { path "nomad/jobs/gitops/freezes/*" }`
  block with `read` and `list` is needed (plus `write` and `destroy` for
  `--enable-freeze-api`).

  Freeze support is on by default, so the fail-closed rule is deliberately
  narrowed to stores that have worked at least once: a freeze store that has
  **never** been readable honours no freezes and holds no applies — it is
  logged as an ERROR at startup, reported as `"store_healthy": false`, shown on
  the console and alerted, but your applies keep working. A store that worked
  and then stopped does hold applies once the cached view passes
  `--freeze-max-staleness`, which is the case where someone may actually be
  relying on a freeze. **If you intend to use freezes, grant the policy and
  check `store_healthy` before you need it**; if you do not, set
  `--freeze-variable-prefix=""`. See
  [Nomad access](docs/setup/nomad-access.md) and
  [Freezing a job](docs/freezing.md#when-the-freeze-store-cannot-be-read).
- **Defaults are unchanged for anything that does not use freezes.** No
  existing flag default, meta key, or diff behaviour changed. With no freeze
  records present, behaviour is identical to v1.1.0.
- No new meta key: a freeze is deliberately *not* expressed in job meta, since
  the whole point is not needing a commit. `docs/meta-keys.md` is unchanged.

### Fixed

- **Regression-suite flake when Nomad is started back to back.** Test ports come
  from a probe-then-close helper, so there is an unavoidable window before the
  agent binds them. On Linux the suite uses host networking, where losing that
  race is not a clean failure: Nomad binds HTTP first, so it can answer
  `/v1/agent/self` and then exit on the RPC or serf bind — surfacing much later
  as a "connection reset by peer" inside an unrelated test. Startup now
  confirms the agent is still alive a second after it first answers, reports
  the cause with the container logs, and retries with fresh ports. Hit once
  while running the v1.2.0 version matrix; test-only, no product change. See
  [Nomad version compatibility](docs/nomad-versions.md#flakes-and-how-the-suite-guards-against-them).

## v1.1.2 — 2026-09-14

Dependency and security-scan patch release. No functional or Nomad-facing
changes.

### Changed

- Go toolchain to 1.27.1 and `apk upgrade` in the container image, clearing the
  open security-scan alerts.
- `golang.org/x/crypto` 0.55.0 → 0.56.0.

> Recorded retrospectively: v1.1.1 and v1.1.2 were tagged without CHANGELOG
> entries. Reconstructed from the Git history of each tag, and neither was
> separately verified against the Nomad version matrix — both are
> dependency-only, with no Nomad-facing change.

## v1.1.1 — 2026-08-31

Dependency patch release. No functional or Nomad-facing changes.

### Changed

- Go toolchain to 1.27.0 in the container image.
- `golang.org/x/crypto` 0.54.0 → 0.55.0, `go-git/v5` 5.19.1 → 5.19.2, and
  related transitive bumps.

## v1.1.0 — 2026-07-31

A small feature and dependency release. All changes are backward compatible;
defaults are unchanged. The minor bump reflects the two additive features (the
`apply_detail` diff field and the `--reclone-interval` flag). Verified against
Nomad 1.9.7, 1.10.5, 1.11.3, and 2.0.4 (full regression suite).

### Changed

- **`/diffs` and the JSON API now explain a policy-blocked diff specifically.**
  A diff held back by the update policy previously showed only "blocked by
  update policy". Diffs now carry an optional `apply_detail` string that names
  the effective policy, where it came from (the job's `gitops_update_policy`
  meta key or the `--default-update-policy` default), and what to change to
  apply it. An unrecognised `gitops_update_policy` value — which is coerced to
  `none` — is reported as such, showing the raw value rather than claiming the
  operator asked for `none`. `apply_detail` appears in the `/diffs` text view
  (in place of the generic line), in the `/api/v1/diffs` and `/healthz` JSON,
  and in the OpenAPI spec. `apply_action` is unchanged. See
  [Applying changes](docs/applying-changes.md#why-a-diff-is-or-is-not-applied).
- **The example `NomadJobDrift` alert now names the drifting job.** It alerts on
  the per-job `nomad_gitops_job_diffs` metric instead of the aggregate count, so
  the alert labels and annotations carry the job and diff type. See
  [`monitoring/alerts.yml`](monitoring/alerts.yml).

### Added

- **`--reclone-interval` / `RECLONE_INTERVAL` (default `24h`, `0` disables).**
  The in-memory git clone is periodically discarded and re-fetched to reclaim
  the go-git object store, which grows with commit churn over a long-running
  process. The reclone runs from the same loop as polling, so it never overlaps
  a pull. See [Configuration](docs/configuration.md).

### Fixed

- **Server shutdown goroutine leak.** `Server.Run` spawned a goroutine that
  blocked on the context to trigger shutdown; when `ListenAndServe` failed early
  (e.g. an unbindable address) that goroutine was left blocked. `ListenAndServe`
  now runs in the background and `Run` selects on both it and the context, so the
  goroutine always ends before `Run` returns.

### Dependencies

- Bump `golang.org/x/crypto` to v0.54.0.
- Bump `github.com/prometheus/client_golang` to v1.24.1.
- Bump `github.com/go-git/go-billy/v5` to v5.9.1.
- Bump `actions/setup-go` to v7 (CI).
- Transitive bumps: `prometheus/common` v0.70.1, `prometheus/procfs` v0.21.1,
  `golang.org/x/net` v0.57.0, `golang.org/x/sys` v0.47.0.

## v1.0.2 — 2026-07-15

A security and dependency patch. No new features and no config, meta-key, or
metric changes. Verified against Nomad 1.9.7, 1.10.5, 1.11.3, and 2.0.4 (full
regression suite). The default Nomad version for a Docker-started regression
run is now 1.9.7 (was 1.9.6).

### Security

- **Cap plan-diff nesting depth to prevent unbounded recursion.**
  `classifyDiff`, `RedactJobDiff`, and the `/diffs` text renderer all walked a
  Nomad plan diff's `Objects` tree with no depth limit. That tree's shape
  follows the HCL job spec in the watched branch, so a deliberately crafted job
  with deep object nesting could drive them into effectively unbounded
  recursion — a stack-overflow crash that takes down the whole process, not a
  recoverable panic. A shared `MaxPlanDiffObjectDepth` (200) now caps traversal:
  classification treats an over-deep diff conservatively (non-image, non-meta,
  so nothing short of a `full` policy could apply it), and redaction and
  rendering stop descending and log a warning. See the new
  [FAQ](docs/faq.md) entry, "A diff is truncated with 'exceeds maximum nesting
  depth'".
- **JSON API bearer-token check no longer hashes the key before comparing.**
  The API auth middleware compared SHA-256 digests of the expected and
  presented tokens; it now compares the raw `Bearer <key>` bytes in constant
  time behind a length gate (`subtle.ConstantTimeCompare`), computed once per
  middleware instance. Same timing guarantee, without hashing sensitive data
  (code scanning alert #17).
- **Periodic security scanning.** A weekly `security-scan` workflow runs
  govulncheck, gosec, and Trivy and uploads SARIF to the repository's Security
  tab (see [docs/development.md](docs/development.md)); added `SECURITY.md`.

### Dependencies

- Bump the `go` directive to 1.25.12 (picks up the `crypto/tls` ECH fix).
- Bump `golang.org/x/net` to v0.55.0.
- Bump the builder base image to `golang:1.26.5-alpine` and the runtime base
  image to `alpine:3.24`.

## v1.0.1 — 2026-07-02

### Fixed

- **Workload identity: warn about the missing-`ttl` footgun, and document it
  (issue #76).** With a task `identity` block that has no `ttl`, Nomad issues a
  non-expiring JWT and never rewrites the file, so login works for the first
  `max_token_ttl` (e.g. 30 min) and then silently breaks — re-login uses the
  stale JWT, `/v1/acl/login` rejects it, and every drift check fails with `ACL
  token expired`. nomad-gitops now logs a WARN at startup when the workload
  identity JWT it reads has no expiry claim, turning a delayed silent failure
  into an immediate, actionable one. The `docs/setup/nomad-access.md` example
  and `examples/nomad-gitops.hcl` now set `ttl` and `change_mode = "noop"` on
  the identity block, with a prominent warning.

## v1.0.0 — 2026-07-01

**Renamed from `nomad-botherer` to `nomad-gitops`.** This is a rename and a
stability milestone — there are **no behaviour changes** on top of v0.9.1. 1.0.0
marks the public surface (CLI flags, environment variables, the `gitops_*` job
meta keys, the Prometheus metric names, the JSON API and `apply_action` values,
and the Docker image path) as stable; future breaking changes to any of these
will require a 2.0.0.

Verified against Nomad 1.9.6, 1.10.5, 1.11.3, and 2.0.2 (full regression
suite). See [docs/nomad-versions.md](docs/nomad-versions.md).

### Breaking changes (all from the rename)

- **Binary / command** renamed `nomad-botherer` → `nomad-gitops`.
- **Docker image** moved `ghcr.io/gerrowadat/nomad-botherer` →
  `ghcr.io/gerrowadat/nomad-gitops`. Existing `nomad-botherer` image tags
  (including `v0.9.1`) remain at the old path; pull the new path going forward.
- **Go module path** `github.com/gerrowadat/nomad-botherer` →
  `github.com/gerrowadat/nomad-gitops`.
- **All Prometheus metrics renamed** `nomad_botherer_*` → `nomad_gitops_*`, and
  the recording-rule series `nomad_botherer:*` → `nomad_gitops:*`. **Update your
  dashboards, alerts, and recording rules.** The shipped `monitoring/*.yml` are
  updated, and the bundled alert names changed `NomadBotherer*` → `NomadGitops*`.
  Four metrics additionally dropped a redundant `nomad_` segment, so a naive
  `nomad_botherer_` → `nomad_gitops_` substitution is **not** correct for these —
  map them explicitly:
  - `nomad_botherer_nomad_api_errors_total` → `nomad_gitops_api_errors_total`
  - `nomad_botherer_nomad_logins_total` → `nomad_gitops_logins_total`
  - `nomad_botherer_nomad_staleness_checks_total` → `nomad_gitops_staleness_checks_total`
  - `nomad_botherer_nomad_token_refreshes_total` → `nomad_gitops_token_refreshes_total`
- **GitHub repository** renamed to `nomad-gitops` (old URLs redirect).

### Not changed

- Environment variables, CLI flags, and the `gitops_*` job meta keys are
  identical — no changes to your job HCL or run configuration.
- The JSON API, `apply_action` values, and all behaviour are unchanged.

## v0.9.1 — 2026-07-01

### Fixed

- **Workload identity now works (issue #74).** v0.9.0 read the task's
  workload-identity token file and used it directly as the Nomad token. That
  does not work: a raw WI JWT authenticates read RPCs but is **rejected by
  Nomad's `Job.Plan` RPC** (`500 … UUID must be 36 characters`), and
  nomad-botherer runs a plan on every drift check — so the documented workload
  identity path was effectively unusable on affected Nomad versions (e.g.
  1.11.3).

  The fix is a **token exchange**: set `--nomad-login-auth-method` /
  `NOMAD_LOGIN_AUTH_METHOD` (the JWT auth method name) and nomad-botherer
  exchanges the identity JWT for a real ACL token via `POST /v1/acl/login`,
  then re-exchanges it before it expires (the exchanged token is short-lived,
  bounded by the auth method's `max_token_ttl`). `--nomad-login-jwt-file` /
  `NOMAD_LOGIN_JWT_FILE` selects the JWT (default `${NOMAD_SECRETS_DIR}/nomad_token`;
  point it at a named identity's file when the auth method audience does not
  match the default identity). New counter
  `nomad_botherer_nomad_logins_total{result}`.

  **Cluster prerequisites** (one-time): a JWT auth method trusting Nomad's JWKS,
  a task `identity` block whose `aud` matches it, and a binding rule mapping the
  job to a policy. Full setup in `docs/setup/nomad-access.md`.

- **Removed the broken auto-detection** of `${NOMAD_SECRETS_DIR}/nomad_token` as
  a token — it only ever produced the failure above. `--nomad-token-file` now
  documents that it must be a real ACL SecretID (not a JWT), and nomad-botherer
  warns if a configured token looks like a JWT and logs an actionable hint when
  a workload-identity file is present but login is not configured.

## v0.9.0 — 2026-06-29

Verified against Nomad 1.9.6, 1.10.5, 1.11.3, and 2.0.2 (full regression
suite). See [docs/nomad-versions.md](docs/nomad-versions.md).

### New features

- **Nomad workload identity for authentication.** When nomad-botherer runs as a
  Nomad job, it can now authenticate to the Nomad API with the task's own
  rotating workload-identity token instead of a static ACL token. Set
  `identity { file = true }` on the task and bind an ACL policy to the job's
  identity; nomad-botherer auto-detects the token at
  `${NOMAD_SECRETS_DIR}/nomad_token`, re-reads it every
  `--nomad-token-poll-interval` (default `30s`), and applies a rotated token to
  the live client without a restart. New flags `--nomad-token-file` /
  `NOMAD_TOKEN_FILE` and `--nomad-token-poll-interval` /
  `NOMAD_TOKEN_POLL_INTERVAL`. A token file takes precedence over a static
  `--nomad-token`, which is retained for manual running and testing. New counter
  `nomad_botherer_nomad_token_refreshes_total{result}`. See
  `docs/setup/nomad-access.md` and `docs/design/nomad-auth.md`; the example job
  in `examples/nomad-botherer.hcl` now uses workload identity. Covered by a
  regression test (`tests/regression/auth_test.go`) that runs against a real
  ACL-enabled Nomad: static token vs anonymous denial, token-file and
  auto-detected workload-identity auth, and live token rotation.

### Changed

- **A `gitops_update_policy` widening now defers drift that accumulated under the
  stricter policy, the same way a job's opt-in does (issue #69).** Previously,
  switching a job `image-only` → `full` (or `none` → either) applied *all* current
  drift on the next reconcile — including non-image changes committed earlier and
  deliberately deferred while the job was `image-only`. That is now treated as
  pre-existing drift and held by default, exactly like drift that pre-dates a
  job gaining the `gitops_managed` tag: changing scope expresses intent about
  future reconciliation, not "deploy the backlog now". The existing
  `--apply-existing-drift` / `APPLY_EXISTING_DRIFT` flag (default off) governs
  both cases — set it to restore the previous apply-everything-on-promotion
  behaviour. Drift on a job whose scope did not change reconciles normally. The
  decision is git-history-derived (no new state); surfaced as before by
  `apply_action=blocked_preexisting_drift` and
  `nomad_botherer_updates_blocked_preexisting_total`. See
  `docs/applying-changes.md` ("Drift that pre-dates a scope change") and
  `docs/design/update-policies.md`.

### Docs

- **The documentation is now a guide set under `docs/`** instead of one giant
  README. The README is a lean landing page; setup, configuration, applying
  changes, rollback, monitoring, and the API each have their own doc, plus new
  pages for common use cases, an FAQ / gotchas list, and the design philosophy.
  Indexed by `docs/README.md`.
- **Added a canonical [meta-key reference](docs/meta-keys.md)** listing every
  `gitops_*` job meta key and its valid values.
- **Added an Apache 2.0 `LICENSE`** and references to it (README, docs, and the
  Docker image's `org.opencontainers.image.licenses` label).

## v0.8.0 — 2026-06-20

Verified against Nomad 1.9.6, 1.10.5, 1.11.3, and 2.0.2 (full regression
suite). See [docs/nomad-versions.md](docs/nomad-versions.md).

### New features

- **Rollback handling: a flap-loop guard and optional active rollback.** Both
  apply only to deployment-producing jobs (service jobs with an `update` stanza
  and health checks); other job kinds are unaffected.
  - **Flap-loop guard** (`--flap-guard` / `FLAP_GUARD`, default `history`).
    Prevents the apply→fail→revert→re-apply loop by asking Nomad's own version
    history whether a recent deployment of the exact HCL spec already failed; if
    so, the re-apply is withheld and surfaced as the new `apply_action`
    `blocked_known_failed`. The guard keys on the spec, not the commit, so it
    releases automatically when Git moves to a spec that has not failed. Modes:
    `history` (read-only, bounded by Nomad's version GC), `tag` (also tags the
    failed version so the block survives GC), `off`. Per-job override via the
    `<prefix>_flap_guard` meta key. New counters
    `nomad_botherer_updates_blocked_known_failed_total{job}` and
    `nomad_botherer_failed_versions_tagged_total{job}`.
  - **Active rollback** (`--allow-rollback` / `ALLOW_ROLLBACK`, default off).
    For managed jobs whose `update` stanza does not set `auto_revert`, reverts a
    failed deployment to the last stable version via a CAS-guarded
    `Jobs.Revert`. Where a job sets `auto_revert`, Nomad's own rollback always
    wins and nomad-botherer stands down (logged once). Per-job override via the
    `<prefix>_rollback` meta key. New `REVERT` operation in
    `nomad_botherer_job_updates_total`; new counter
    `nomad_botherer_rollbacks_total{job,result}`.
  - Recommended practice is documented in the new README "Rollback" section:
    prefer `auto_revert` in the job HCL; let nomad-botherer's job be to not
    fight the revert. No persistent state is introduced — all signals come from
    Nomad's version history and deployment outcomes.

## v0.7.0 — 2026-06-14

### New features

- **Deregistration of jobs removed from the repo, and clear logging when a
  job leaves GitOps management.** A managed job leaves scope two ways, both
  logged: the `gitops_managed` tag is removed (job still in the repo — it is
  left running, never deregistered, logged via the meta-change tracker), or
  the job is removed from the repo entirely (file deleted or renamed). The
  latter is surfaced as `missing_from_hcl` and, by default, left running
  (`observation_only`). `--enable-deregister` / `ENABLE_DEREGISTER` (default
  off) deregisters it, but only when the live job carries
  `gitops_managed=true`, its effective policy is `full`, and it has been
  continuously orphaned for `--deregister-grace` / `DEREGISTER_GRACE`
  (default `5m`); live state is re-checked immediately before the call.
  Deregistration is a graceful stop by default; `--deregister-purge` /
  `DEREGISTER_PURGE` purges. New `apply_action` values `queued_deregister`
  and `deregister_pending_grace`; new counter
  `nomad_botherer_jobs_left_management_total{job,reason}`; `DEREGISTER`
  appears in `nomad_botherer_job_updates_total`.

## v0.6.0 — 2026-06-14

Refinements to the GitOps apply side introduced in v0.5.0. All defaults stay
conservative (detection-only).

### New features

- **Changes confined to nomad-botherer's own meta keys are not, on their
  own, drift.** When a commit adds or changes only a `gitops_*` key on a
  running job, that diff is neither applied nor counted as drift by default:
  re-registering a job purely to stamp our keys onto it is disruptive and
  needless, since the HCL is already authoritative for them. The keys
  converge opportunistically on the next real update (an image bump under
  `image-only` carries them along). Two new flags control this independently:
  `--apply-meta-only-changes` / `APPLY_META_ONLY_CHANGES` (default off) and
  `--count-meta-only-changes` / `COUNT_META_ONLY_CHANGES` (default off).
  Surfaced by the new `nomad_botherer_meta_only_diffs_total{job}` counter and
  the meta-change logs. A diff mixing a meta change with any other change is
  unaffected.
- **Drift that pre-existed a job entering scope is not applied by default.**
  When the managed tag is added to a job that already differs from its HCL
  (e.g. an image bumped in Git before the tag), that drift is not
  retroactively applied — only changes committed after opt-in are.
  `--apply-existing-drift` / `APPLY_EXISTING_DRIFT` (default off) applies it
  instead. The decision is derived from git history (was the tag present in
  the commit before HEAD for the job's file?), so it holds identically
  whether the tag was added while running or before startup — a restart never
  freezes an already-managed cluster. A file created with the tag in one
  commit is not a retroactive opt-in and applies. Glob-selected jobs have no
  opt-in moment and are unaffected. Counted in
  `nomad_botherer_updates_blocked_preexisting_total{job}`.
- **Every diff carries an `apply_action` explaining whether and why it will
  (not) be applied** — `queued`, `blocked_by_policy`,
  `blocked_preexisting_drift`, `blocked_creation_disabled`,
  `skipped_meta_only`, `observation_only`, or `no_actionable_change`. Shown on
  `/diffs`, in the `/api/v1/diffs` and `/healthz` JSON, and in the OpenAPI
  spec.

### Fixed

- **Update-queue race on re-enqueue of an in-flight update.** Re-enqueuing an
  update with the same ID while it was `IN_PROGRESS` mutated the in-flight
  update's fields, which the applier reads without holding the queue lock.
  In-progress updates are now left strictly untouched.

## v0.5.0 — 2026-06-13

### Breaking changes

- **Git is always the source of truth for nomad-botherer's own behaviour,
  and `--managed-meta-hcl-canonical` / `MANAGED_META_HCL_CANONICAL` is
  removed** (passing the flag is now a startup error). When a job has an
  HCL file in the repo, that file alone decides selection and update
  policy, in both directions:
  - `gitops_managed = "true"` in HCL selects the job even when the running
    job's meta does not carry it; the missing live key is itself drift and
    converges through the normal apply path (policy permitting). Opting a
    running job in is a single commit — previously (v0.3.0 behaviour,
    where live meta was the source of truth) adding the key in Git did
    nothing until someone manually re-registered the job.
  - A stale `gitops_managed` key on a live job whose HCL does *not* carry
    it never selects the job. Previously the live key kept such jobs
    selected and they were misreported as `missing_from_hcl`.

  Live meta only drives behaviour for jobs Git knows nothing about
  (`missing_from_hcl` detection). Live-side key changes on jobs with HCL
  are still noticed, logged, and counted — they just never change
  behaviour.

### New features

- **GitOps apply: nomad-botherer can now mutate jobs.** When drift is
  detected for a managed job, it can re-register the job from its HCL —
  implementing the async-queue design from
  `docs/design/gitops-job-updates.md` and the policy model from
  `docs/design/update-policies.md`. Everything defaults to
  detection-only:
  - Per-job update policies: `none` (default), `image-only` (apply only
    when the entire plan diff is Docker image fields), `full`. Set the
    default with `--default-update-policy` / `DEFAULT_UPDATE_POLICY`;
    override per job with the `gitops_update_policy` meta key in HCL.
  - First-time registration of jobs missing from Nomad is additionally
    gated on `--enable-job-creation` / `ENABLE_JOB_CREATION` (default off)
    and requires policy `full`.
  - Every write is plan-first and CAS-protected (`EnforceIndex` with the
    `JobModifyIndex` captured at detection); conflicts mark the update
    `FAILED` and the next cycle re-detects. Autoscaled groups register
    with `PreserveCounts`, and autoscaler-owned Count/Scaling churn never
    triggers an update.
  - Updates flow through an in-memory queue drained by a separate apply
    loop (`--apply-interval` fallback cadence); newer commits supersede
    pending updates for the same job. The queue is visible at
    `GET /api/v1/updates` and in four new metrics
    (`nomad_botherer_job_updates_total`, `..._job_updates_pending`,
    `..._updates_blocked_by_policy_total`,
    `..._updates_blocked_creation_disabled_total`).
  - Deregistration (`missing_from_hcl`) remains observation-only.
  - The web console index shows the apply mode (default policy, job
    creation flag, pending update count), and the regression suite gains
    end-to-end apply scenarios against a real cluster, including the
    negative test that the defaults never write.
  - Meta keys under the managed prefix that nomad-botherer cannot act on
    are flagged: unknown keys (typos like `gitops_managd` or
    `gitops.managed`) log at WARN, recognised keys with unusable values
    (`gitops_managed = "True"`) log at ERROR. Logged once per unique
    issue; counted every cycle in
    `nomad_botherer_meta_key_issues_total{job,issue}`.
  - Changes to managed-prefix meta keys are noticed and logged with their
    behavioural consequence: opting a job in or out of management,
    switching update policy (including falling back to the default when
    the key is removed), and live jobs losing keys to a manual
    `nomad job run`. Logged at INFO with old/new values and what the tool
    does to honour the change; counted in
    `nomad_botherer_meta_key_changes_total{job,source}`. The first check
    after startup is a silent baseline.

### Changed

- **Test coverage raised from 78% to 88% of statements.** `internal/config`
  and `internal/nomad` are at 100%, `internal/server` at 99%, and
  `internal/gitwatch` went from 66% to 92% — Clone, pull, and Run are now
  exercised against real on-disk git repositories instead of only mocks.
  No production code changed.

### Fixed

- **Regression suite runs alongside a real Nomad agent.** The Docker-managed
  test Nomad uses host networking on Linux but only pinned the HTTP port,
  leaving RPC (4647) and serf (4648) at their defaults — so the suite failed
  to start on any host already running Nomad. All three ports are now pinned
  to free ports, and the test agent binds to loopback only so it is not
  exposed on the LAN.

## v0.4.0 — 2026-06-11

### Security

- **Dependency updates for known vulnerabilities.** Go toolchain 1.25.6 →
  1.25.11 and `golang.org/x/crypto` v0.50.0 → v0.52.0. `govulncheck` reported
  21 vulnerabilities reachable from this codebase at the old versions
  (stdlib `net/http`, `crypto/tls`, `crypto/x509`, `html/template`, and the
  x/crypto SSH code used for git auth); it reports none after the upgrade.
- **Webhook request bodies are capped at 25 MB** (GitHub's own payload limit).
  Previously the body was read into memory without limit, allowing memory
  exhaustion via a single large request.
- **`--git-token` is now refused with a plain `http://` repo URL**, which
  would send the token in cleartext. Use `https://` or SSH.
- **API key comparison no longer leaks the key length.** Both sides of the
  bearer-token check are SHA-256 hashed before the constant-time compare.
- **Hardening headers on all HTTP responses**: `X-Content-Type-Options:
  nosniff`, `X-Frame-Options: DENY`, a restrictive `Content-Security-Policy`,
  and `Referrer-Policy: no-referrer`.
- **Plan diffs redact potentially sensitive values by default.** Env vars,
  template bodies, and fields with secret-like names (`password`, `token`,
  `secret`, ...) are replaced with `[REDACTED]` and annotated
  `(value redacted)` before the diff is stored, so `/diffs` never shows them.
  The diff structure and field names are preserved, and the `/diffs` output
  carries a banner saying redaction is active. Controlled by
  `--redact-secrets` / `REDACT_SECRETS` (default `true`); redactions are
  counted in `nomad_botherer_diff_fields_redacted_total`.

### Breaking changes

- **gRPC API and `nbctl` CLI removed.** The gRPC server, proto definitions,
  generated bindings, and the `nbctl` CLI are gone. The `--grpc-listen-addr`
  and `--grpc-api-key` flags are removed.

### New features

- **JSON API** (`/api/v1/`): a plain HTTP/JSON API replaces the gRPC server.
  Enable it by setting `--api-key` / `API_KEY`. All endpoints require
  `Authorization: Bearer <key>`. Available endpoints:
  - `GET /api/v1/diffs` — current job diffs
  - `GET /api/v1/selected-jobs` — jobs selected for monitoring and why
  - `GET /api/v1/status` — git watcher status
  - `GET /api/v1/version` — build version / commit / date
  - `POST /api/v1/refresh` — trigger immediate git pull
  - `GET /api/openapi.json` — OpenAPI 3.0 spec (public, no auth required)

## v0.3.0 — 2026-06-02

### Breaking changes

- **Nomad job meta is now the source of truth for managed-meta-prefix selection.**
  Previously, if the HCL file for a job declared `gitops_managed = "true"` but
  the running Nomad job did not carry that key, the job was still selected and
  diffed. Now the live Nomad job's meta is checked instead. A job is only
  selected if the running job carries `gitops_managed = "true"` (or whichever
  key the configured prefix produces).

  The HCL meta is used as a fallback for jobs that do not yet exist in Nomad
  (so new jobs are still detected as `missing_from_nomad`).

  To restore the previous behaviour, set `--managed-meta-hcl-canonical`
  (`MANAGED_META_HCL_CANONICAL=true`).

## v0.2.0 — 2026-06-02

### Breaking changes

- **Meta key separator changed from `.` to `_`.** The opt-in meta key is now
  `gitops_managed = "true"` (previously `"gitops.managed" = "true"`). This
  makes the key a valid HCL2 identifier, allowing the cleaner block form:

  ```hcl
  meta {
    gitops_managed = "true"
  }
  ```

  instead of the object-expression form with quoted keys. Any existing job HCL
  using the old dotted key must be updated before upgrading. Jobs using the
  previous key format will no longer be selected after this change.

  The custom prefix configured via `--managed-meta-prefix` / `MANAGED_META_PREFIX`
  works the same way: a prefix of `myorg` now produces `myorg_managed`. When
  choosing a custom prefix, keeping `gitops` as a root (e.g. `gitops_myteam`)
  is recommended so all nomad-botherer keys remain visually grouped.

## v0.1.2 — 2026-06-02

### Security fixes

- Fixed three security bugs introduced in earlier releases:
  - SSH host key verification was disabled by default, allowing MITM attacks on git clones over SSH. Host key checking is now on by default; the `--git-ssh-known-hosts` flag lets you point at a custom known_hosts file.
  - The HTTP server had no read/write timeouts, leaving it open to slowloris-style connection exhaustion. Timeouts are now applied.
  - Webhook signatures were not verified when no `--webhook-secret` was configured, accepting any POST as a valid push event. Webhooks are now rejected if no secret is configured.

### New features

- **Job selection** (`--job-selector-glob`, `--managed-meta-prefix`): Two independent mechanisms for scoping which jobs nomad-botherer watches. `--job-selector-glob` selects by name pattern (e.g. `myteam-*`); `--managed-meta-prefix` selects jobs that carry a meta key with the given prefix (default `gitops`, meaning `gitops.managed = "true"` opts a job in — note: renamed to `gitops_managed` in v0.2.0). Jobs matching either selector are watched; jobs matching neither are ignored.
- **gRPC server disabled by default**: The gRPC server no longer binds to `:9090` on startup. Set `--grpc-listen-addr` (or `GRPC_LISTEN_ADDR`) to enable it. This avoids unexpected port conflicts and makes the `--grpc-api-key` requirement easier to enforce.

### Correctness

- Replaced empirical Nomad API workarounds with behaviour documented in the Nomad source and HTTP API:
  - Job list calls now use `?meta=true` (documented query parameter) to retrieve job meta in the list response, removing a redundant per-job `Info()` call.
  - Jobs stopped via Nomad's deregister-without-purge set `Stop=true` on the job record. The differ now copies this field onto the parsed HCL job before planning, preventing a spurious `Stop` field diff.
  - `hasContentDiff` now recognises `Type="None"` (defined as `DiffTypeNone` in `nomad/structs/diff.go`) as a no-op task group result, avoiding false positives on plan responses for unchanged jobs.

### Testing

- Added a full regression test suite (`tests/regression/`) covering drift detection, end-to-end HTTP and gRPC flows, Prometheus metrics, webhook handling, security behaviours, and job selection. The suite runs against a real Nomad instance and is tagged `//go:build regression` so it does not run in CI by default. See the Testing section of the README for how to run it.
- Verified against Nomad 1.9.6, 1.10.5, 1.11.3, and 2.0.2. All tests pass on all four versions.

### Documentation

- Added a Getting Started section to the README with a minimal working example.
- Added `examples/nomad-botherer.hcl`: a commented Nomad job definition for running nomad-botherer on a Nomad cluster, covering all configuration options.
- Added design intent documentation: `docs/proposals/` covers the planned apply side and change checkpointing; `docs/prior-art.md` surveys existing tooling and the problems nomad-botherer is designed to avoid.

### Dependencies and tooling

- Updated Go to 1.25.6.
- Switched protobuf code generation from `protoc` + `arduino/setup-protoc` to `buf`. Added a CI check for proto drift.
- Bumped `github.com/go-git/go-git/v5` to 5.19.1.
- Bumped `google.golang.org/grpc` to 1.81.1.
- Updated GitHub Actions: `actions/checkout` v6, `actions/setup-go` v6, `docker/build-push-action` v7, `docker/login-action` v4, `docker/metadata-action` v6, `docker/setup-buildx-action` v4, `docker/setup-qemu-action` v4.

---

## v0.1.1 — 2026-05-11

- Added gRPC API (`GetDiffs`, `GetStatus`, `TriggerRefresh`, `GetVersion`) with API key authentication.
- Added `nbctl` CLI for interacting with the gRPC API.
- Added Prometheus metrics endpoint (`/metrics`).
- Added webhook endpoint for GitHub push events (`/webhook`).
- Added staleness checks (`--max-git-staleness`, `--max-nomad-staleness`).
- Documentation and Docker publishing improvements.

## v0.1.0 — 2026-05-10

- Initial release. HTTP server with `/healthz`, `/diffs`, and `/` endpoints. Git polling and Nomad diff detection.
