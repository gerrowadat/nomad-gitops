# Monitoring

nomad-gitops exposes its state three ways: a JSON `/healthz` summary, a
Prometheus `/metrics` endpoint, and the [JSON API](json-api.md).

## `/healthz`

Returns **HTTP 200** once the server has built its initial state (completed the
first git clone and the first diff check). Until then it returns **HTTP 503**
with `"status": "starting"`.

```json
{
  "status": "diffs_detected",
  "diff_count": 2,
  "diffs": [
    {
      "job_id": "api-server",
      "hcl_file": "jobs/api-server.hcl",
      "diff_type": "modified",
      "detail": "Nomad plan shows diff type \"Edited\""
    },
    {
      "job_id": "legacy-worker",
      "diff_type": "missing_from_hcl",
      "detail": "job is running in Nomad (status: running) but has no HCL definition in the repo"
    }
  ],
  "last_check": "2024-01-15T12:00:00Z",
  "git_commit": "abc1234def5678",
  "git_updated": "2024-01-15T11:59:50Z"
}
```

`"status"` is `"ok"` when there are no diffs, `"diffs_detected"` when drift is
detected, and `"starting"` (with HTTP 503) before the first diff check completes.

When any job is [frozen](freezing.md), the response also carries
`"frozen_count"` and a `"frozen"` array of `{job_id, reason, expires_at,
state}`, so a health check answers "what is paused?" without a second request.
Note the status stays `"diffs_detected"` for a frozen job that is drifting: a
freeze withholds writes, it does not hide drift.

The `/diffs` endpoint and all `/api/v1/` endpoints that return state also return
HTTP 503 during startup.

By default (`--redact-secrets`), values that might be secrets are redacted from
plan diffs before they are stored, so `/diffs` shows them as `[REDACTED]` with a
`(value redacted)` annotation, and a banner in the output says so. This covers
all env vars, template bodies (`template` stanza contents), and any field whose
name contains a secret-like keyword (e.g. `Meta[db_password]`,
`Config[registry_token]`). The shape of the diff — field names, added/deleted/
edited markers, nesting — is unchanged.

## `/metrics`

Standard Prometheus exposition endpoint. All metric names are prefixed with
`nomad_gitops_`.

### Drift state

These metrics describe the current relationship between the git repo and the
live Nomad cluster. They are reset and recomputed on every diff check.

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_drifted_jobs` | Gauge | `diff_type` | Number of jobs currently in each drift state. The simplest signal for "is anything wrong?" — alert on `sum(nomad_gitops_drifted_jobs) > 0`. |
| `nomad_gitops_job_diffs` | Gauge | `nomad_job`, `diff_type` | 1 for every (nomad_job, diff_type) pair currently detected. Useful for per-job dashboards or filtering by job name. |
| `nomad_gitops_job_drift_first_seen_timestamp_seconds` | Gauge | `nomad_job`, `diff_type` | Unix timestamp of when drift was first detected for this job. Absent when no drift is present. `time() - metric` gives how long the job has been drifting — use this to distinguish a deploy in progress from a job that's been stuck for hours. |

> **The Nomad job name is exposed in the `nomad_job` label, not `job`.**
> Prometheus reserves the `job` label for the scrape target's job name and, with
> the default `honor_labels: false`, would rename a colliding exposition label to
> `exported_job`. Using `nomad_job` avoids that collision, so queries, dashboards,
> and the shipped [alert rules](../monitoring/alerts.yml) can reference
> `{{ $labels.nomad_job }}` directly under any scrape config.

### Diff checks

These counters and timestamps describe the diff check loop itself — how often it
runs and whether it is working correctly.

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_diff_checks_total` | Counter | — | Total diff checks run since startup. Use `rate()` to confirm the loop is running at the expected frequency. |
| `nomad_gitops_diff_checks_skipped_total` | Counter | — | Checks skipped because neither the Nomad Raft index nor the git commit changed since the last run. A high skip rate is normal and indicates the optimisation is working. |
| `nomad_gitops_last_check_timestamp_seconds` | Gauge | — | Unix timestamp of the most recent completed diff check. Alert when `time() - metric` exceeds 2× `--diff-interval` to catch a stuck check loop. |
| `nomad_gitops_api_errors_total` | Counter | `op` (`info`, `plan`, `list`, `register`, `deregister`, `versions`, `deployments`, `deployment`, `revert`, `tag`) | Nomad API call failures by operation. `info` = job lookup, `plan` = drift plan, `list` = listing all jobs, `register`/`deregister`/`revert` = apply-side writes, `versions`/`deployments`/`deployment` = rollback and flap-guard reads, `tag` = flap-guard version tagging. A rising count means results may be incomplete for that operation. |
| `nomad_gitops_hcl_parse_errors_total` | Counter | — | HCL files that failed to parse via the Nomad API. These files are skipped; the rest of the check continues. |
| `nomad_gitops_hcl_non_job_files_skipped_total` | Counter | — | HCL files that were skipped because they contain no `job` stanza (e.g. ACL policies, volumes). Expected and normal; a rising rate may indicate `--hcl-dir` is set too broadly. |
| `nomad_gitops_jobs_skipped_by_selector_total` | Counter | `source` (`hcl`, `nomad`) | Jobs skipped because they did not match the selection criteria (glob or managed meta key), by where they were seen. Expected on a shared cluster with unmanaged jobs. |
| `nomad_gitops_diff_fields_redacted_total` | Counter | — | Plan-diff field values replaced with `[REDACTED]` before storage (only when `--redact-secrets` is on). A rising count means drifted jobs have changes in env vars, templates, or secret-like fields. |
| `nomad_gitops_updates_blocked_by_policy_total` | Counter | `nomad_job`, `policy` | Diffs that would have produced a JobUpdate but were filtered out by the effective update policy. Watch this to find jobs accumulating unapplied drift. |
| `nomad_gitops_updates_blocked_creation_disabled_total` | Counter | `nomad_job` | First-time registrations blocked because `--enable-job-creation` is off. |
| `nomad_gitops_job_updates_total` | Counter | `operation`, `status` | JobUpdates reaching a terminal state (`SUCCEEDED`, `FAILED`, `SUPERSEDED`, `HELD`). Operation is `REGISTER`, `DEREGISTER`, or `REVERT`. `HELD` means a [freeze](freezing.md) landed between detection and apply. |
| `nomad_gitops_job_updates_pending` | Gauge | — | Updates currently waiting to be applied. |
| `nomad_gitops_oldest_pending_update_age_seconds` | Gauge | — | Age of the oldest update still waiting (`PENDING` or `IN_PROGRESS`); `0` when nothing is waiting. Updates normally apply within one `--apply-interval`, so a growing value means the apply loop is stuck rather than busy — a pending *count* alone cannot tell you that. |
| `nomad_gitops_meta_key_issues_total` | Counter | `nomad_job`, `issue` | Job meta keys under the managed prefix that nomad-gitops cannot act on: `unknown_key` (e.g. a typo like `gitops_managd` or `gitops.managed`) or `invalid_value` (a recognised key with an unusable value, e.g. `gitops_managed = "True"`). Counted every cycle the issue persists; logged once per unique issue (WARN for unknown keys, ERROR for bad values). |
| `nomad_gitops_meta_key_changes_total` | Counter | `nomad_job`, `source` | Managed-prefix meta keys added, removed, or changed between check cycles, on the HCL side (a commit changed them) or the live side (someone re-registered the job manually). Each transition is also logged at INFO with the behavioural consequence. |
| `nomad_gitops_meta_only_diffs_total` | Counter | `nomad_job` | Diffs confined to nomad-gitops's own meta keys, detected per check cycle. By default these are neither counted as drift nor applied (`--count-meta-only-changes`, `--apply-meta-only-changes`); they converge on the next real update. A non-zero rate is normal after opting a running job in via a commit. |
| `nomad_gitops_updates_blocked_preexisting_total` | Counter | `nomad_job` | Updates not enqueued because the drift pre-dated a scope change that brought it in — the job's opt-in (managed tag added) or a policy widening (e.g. `image-only` → `full`). Enable applying it with `--apply-existing-drift`. |
| `nomad_gitops_jobs_left_management_total` | Counter | `nomad_job`, `reason` | Managed jobs that left GitOps management, by reason: `tag_removed` (the managed tag was dropped from HCL) or `removed_from_repo` (HCL file deleted or job renamed). Counted once per transition. See [Deregistration](applying-changes.md#deregistration-jobs-removed-from-the-repo). |
| `nomad_gitops_updates_blocked_known_failed_total` | Counter | `nomad_job` | Registrations withheld by the flap-loop guard because the spec matches a recent failed deployment. A persistent non-zero value means a job is stuck on a known-bad commit awaiting a fix in Git. See [Rollback](rollback.md). |
| `nomad_gitops_rollbacks_total` | Counter | `nomad_job`, `result` | Active-rollback outcomes: `queued` (a revert was enqueued), `deferred_auto_revert` (stood down because the job sets `auto_revert`), `no_stable_version` (no earlier stable version to revert to), `held_by_freeze` (the job is [frozen](freezing.md)). See [Rollback](rollback.md). |
| `nomad_gitops_failed_versions_tagged_total` | Counter | `nomad_job` | Failed versions tagged by `--flap-guard=tag` so the block survives Nomad's version GC. |
| `nomad_gitops_token_refreshes_total` | Counter | `result` | Re-reads of the `--nomad-token-file`: `rotated` (the token changed and was applied) or `error` (the file could not be read; previous token kept). See [Nomad access](setup/nomad-access.md). |
| `nomad_gitops_logins_total` | Counter | `result` | Workload-identity token exchanges via `/v1/acl/login` (`--nomad-login-auth-method`): `success` (a fresh ACL token was obtained and applied) or `error` (the exchange failed; previous token kept). A rising `error` count means the JWT/auth-method/binding-rule setup is wrong — check the startup log. See [Nomad access](setup/nomad-access.md#workload-identity-recommended-under-nomad). |

### Freezes

These describe [freezes](freezing.md): temporary, operator-set holds on
applying changes to a job. They are recomputed from the freeze store on every
diff cycle. A cluster with nothing frozen reports zeros and no per-job series.

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_frozen_jobs` | Gauge | — | Jobs whose writes are currently withheld by a freeze. The single "is anything paused?" number. |
| `nomad_gitops_job_frozen` | Gauge | `nomad_job` | `1` for each job with a freeze in force; absent otherwise. The join series for the shipped freeze alerts and for per-job dashboards. An expired record is not in force and does not appear here. |
| `nomad_gitops_job_freeze_created_timestamp_seconds` | Gauge | `nomad_job` | When the freeze was set (the Nomad Variable's `CreateTime`). `time() - metric` is how long the job has been frozen — the number that says a freeze has been forgotten. |
| `nomad_gitops_job_freeze_expires_timestamp_seconds` | Gauge | `nomad_job` | When the freeze expires. **Deliberately absent for an indefinite freeze**, which is what makes those queryable as `nomad_gitops_job_frozen unless on(nomad_job) <this>`. |
| `nomad_gitops_freeze_records` | Gauge | `state` (`active`, `indefinite`, `expired`, `malformed`) | Freeze records by state. `expired` records suppress nothing but are kept as the record of why a job was frozen; `malformed` ones *are* holding writes, read conservatively as indefinite. |
| `nomad_gitops_freeze_store_last_read_timestamp_seconds` | Gauge | — | Last successful read of the freeze store; absent until the first one succeeds. Once it is older than `--freeze-max-staleness`, every apply is held (unless `--freeze-fail-open`). |
| `nomad_gitops_freeze_store_errors_total` | Counter | `op` (`list`, `read`, `write`, `delete`) | Errors talking to Nomad Variables under the freeze prefix. Usually a missing ACL policy — a workload identity's implicit Variable access does not reach the freeze path. A store that has *never* been readable honours no freezes and holds no applies; one that worked and then stopped holds applies once the view goes stale. See [Freezing a job](freezing.md#when-the-freeze-store-cannot-be-read). |
| `nomad_gitops_applies_held_by_freeze_total` | Counter | `operation` (`REGISTER`, `DEREGISTER`, `REVERT`) | Writes actually withheld by a freeze. Counts only writes that would otherwise have happened, so it is not inflated by jobs a policy was already holding. |

### Git tracking

These metrics describe the in-memory git clone and polling loop.

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_git_fetches_total` | Counter | — | Total remote fetch/clone attempts. Each poll interval triggers one. |
| `nomad_gitops_git_fetch_errors_total` | Counter | — | Fetch/clone attempts that failed. A rising count means new commits are not being picked up; diff checks continue against the last known commit. |
| `nomad_gitops_git_last_update_timestamp_seconds` | Gauge | — | Unix timestamp of the last successful fetch. Alert when `time() - metric` is significantly larger than `--poll-interval` to catch a stuck git loop. |

### Webhooks

These metrics describe incoming webhook events from GitHub.

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_webhook_events_total` | Counter | `event` (`push`, `ping`, `unknown`, `error`) | Webhook events received by type. `push` events trigger an immediate fetch. `error` events indicate a failed delivery (bad signature, parse error, etc.). |
| `nomad_gitops_last_webhook_success_timestamp_seconds` | Gauge | — | Unix timestamp of the last successfully processed webhook. Zero if no webhook has been received yet. |
| `nomad_gitops_last_webhook_failure_timestamp_seconds` | Gauge | — | Unix timestamp of the last failed webhook delivery. Zero if no failure has occurred. |

### Staleness checking

These counters are only non-zero when `--max-git-staleness` or
`--max-nomad-staleness` is configured.

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_git_staleness_refreshes_total` | Counter | — | Git fetches triggered because `time() - nomad_gitops_git_last_update_timestamp_seconds` exceeded `--max-git-staleness`. A rising count means the normal polling or webhook path is not keeping the repo current. |
| `nomad_gitops_staleness_checks_total` | Counter | — | Nomad diff checks triggered because `time() - nomad_gitops_last_check_timestamp_seconds` exceeded `--max-nomad-staleness`. A rising count means the normal diff loop is falling behind. |

### Outbound TLS

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_tls_handshakes_total` | Counter | `target` (`nomad`, `git`), `version`, `group`, `hybrid` | Outbound TLS handshakes that passed server certificate verification, and the key-exchange group each negotiated under `--tls-key-exchange`. `hybrid="false"` means the peer did not support a hybrid post-quantum group and the connection fell back to classical `X25519` or `P-384`. In a TLS 1.2 handshake the group is not known when it is counted, so `group` is `unknown`; TLS 1.2 has no hybrid groups. The count is taken at certificate verification, so a handshake that fails after it (for example the server rejecting a missing client certificate) is still counted. A handshake that fails earlier (for example a P-256-only peer under the default mode) is not counted; it shows up as `nomad_gitops_api_errors_total` or `nomad_gitops_git_fetch_errors_total`. `sum by (target) (rate(nomad_gitops_tls_handshakes_total{hybrid="false"}[1h]))` finds peers that still need upgrading before `hybrid-only` is safe. |

### Service info

| Metric | Type | Labels | What it tells you |
|--------|------|--------|-------------------|
| `nomad_gitops_info` | Gauge | `version` | Always 1. The `version` label holds the build version string. Useful for tracking rollouts: `count by(version)(nomad_gitops_info)`. |

## Sample Prometheus configuration

The [`monitoring/`](../monitoring/) directory contains ready-to-use
configuration files:

| File | Contents |
|------|----------|
| [`monitoring/prometheus.yml`](../monitoring/prometheus.yml) | Scrape configuration for nomad-gitops |
| [`monitoring/recording_rules.yml`](../monitoring/recording_rules.yml) | Pre-aggregated series for dashboards and alerts |
| [`monitoring/alerts.yml`](../monitoring/alerts.yml) | Alerting rules covering drift, service health, git, webhooks, and the apply queue |

The alerts cover:

- **NomadJobDrift** — any drift detected for more than 5 minutes, alerting per job so the alert names the drifting job and diff type
- **NomadJobModifiedPersistent** — a job's config has diverged from git for over 1 hour
- **NomadJobMissingFromNomad** — a git-defined job has been absent from Nomad for over 15 minutes
- **NomadJobMissingFromHCL** — a running Nomad job has no HCL file in the repo for over 1 hour
- **NomadGitopsCheckStale** — no diff check has completed in over 5 minutes
- **NomadGitopsGitFetchFailing** — git fetches have been failing for 10 minutes
- **NomadGitopsGitStale** — the in-memory git clone has not refreshed in over 30 minutes
- **NomadGitopsAPIErrors** — Nomad API calls are failing
- **NomadGitopsDown** — Prometheus cannot reach the `/metrics` endpoint
- **NomadGitopsWebhookErrors** — webhook deliveries are consistently failing
- **NomadGitopsUpdatesNotDraining** — updates have been queued but unapplied for over 15 minutes, meaning the apply loop is stuck rather than busy
- **NomadGitopsJobFrozen** — a job has been [frozen](freezing.md) for over a day
- **NomadGitopsJobFrozenIndefinite** — a freeze has no expiry, so it will never lift on its own
- **NomadGitopsFreezeExpired** — an expired freeze record was left in place
- **NomadGitopsFreezeMalformed** — a freeze record cannot be parsed, and is holding writes conservatively
- **NomadGitopsFreezeStoreErrors** — Nomad Variables calls against the freeze prefix are failing
- **NomadGitopsFreezeViewStale** — the freeze view is too stale to write against, so every apply is held

The freeze alerts are **additive**: the drift alerts above keep firing for a
frozen job, because you froze it knowing it was drifting and a mechanism that
silences alerts as a side effect of an incident action is how drift gets
forgotten. For quiet during a known incident, use an Alertmanager silence on
the `nomad_job` label.
