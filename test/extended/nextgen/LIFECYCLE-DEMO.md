# Lifecycle demo: end-to-end on forks

This documents a full, runnable demonstration of
[openshift/enhancements#2080 — Introduce Next Generation Test Suites](https://github.com/openshift/enhancements/pull/2080),
driven by **mock Sippy data** and landed as real pull requests on **forks only**
(`miyadav/origin`, `miyadav/release`) — never `openshift/*`.

It shows a test moving through every lifecycle stage, plus the two-repo nature of
the change.

## The PRs

| # | PR | Enhancement step it demonstrates |
|---|----|----------------------------------|
| 1 | [miyadav/origin#2 — seed existing tests](https://github.com/miyadav/origin/pull/2) | **Migration seeding**: assign existing tests to a starting suite from history (not everyone into `candidate`). |
| 2 | [miyadav/release#1 — wire a job to a lifecycle suite](https://github.com/miyadav/release/pull/1) | **Release-repo wiring**: a non-gating `candidate` validation job runs alongside existing jobs. |
| 3 | [miyadav/origin#3 — promote candidate → active](https://github.com/miyadav/origin/pull/3) | **Promotion** on Sippy evidence (≥95% over ≥100 runs). |
| 4 | [miyadav/origin#4 — promote active → stable](https://github.com/miyadav/origin/pull/4) | **Promotion** on Sippy evidence (≥99.5%), based on PR #3 to show the chain. |

PRs #3 and #4 were opened by `hack/lifecycle-promote.sh` — the agent **opens PRs,
never merges**, exactly as the enhancement states.

## Three-column mapping

| Enhancement point | Implementation (this repo) | Where exercised |
|---|---|---|
| `ote.Suites(...)` membership decorator | `pkg/test/extensions/suitelabel` | every seeded/promoted test |
| Static suite registration + label selection | `pkg/testsuites/standard_suites.go` (5 suites) | selects members by CEL on `labels` |
| Promotion rules (candidate→active→stable) | `lifecycle.DecidePromotion` | PRs #3, #4 |
| History-based seeding rules | `lifecycle.SeedStage` | PR #1 |
| "agent removes Informing() leaving candidate" | seed strips `ote.Informing()` for active/stable | PR #1 (pull_secrets, audit) |
| Upstream `[Conformance]` assigned centrally | agent **skips** inline edit, reports `minimal` | PR #1 (DNS entry) |
| Shard runtime balance (~10%) | `lifecycle.WithinShardTolerance` | unit tested |
| Agent opens PRs, never merges | `cmd/lifecycle-agent` + `hack/lifecycle-promote.sh` | PRs #3, #4 |
| Release wires jobs to suite names | `demos/nextgen-lifecycle-suites/` (release fork) | PR #2 |

## What is REAL vs MOCK vs illustrative

- **REAL (compiles, unit-tested, no cluster needed):**
  - the decorator → label → CEL qualifier mechanism (`suitelabel`, `standard_suites.go`)
  - all decision logic in `pkg/test/extensions/lifecycle` (`DecidePromotion`, `SeedStage`, `WithinShardTolerance`) with table-driven tests
  - the in-source edits the agent makes (seeding + promotion), landed as real PR diffs
- **MOCK (stubbed, clearly marked, `TODO` to replace with the Sippy API):**
  - pass rates / run counts / history in `seed-history.mock.json` and the `promote` flags
  - `test/extended/nextgen/sippy_stub.go` hard-coded stats for the e2e narration specs
- **Illustrative (not wired live):**
  - `demos/nextgen-lifecycle-suites/` in the release fork — shown outside
    `ci-operator/config/` so it needs no prowgen regeneration.

## Reproduce

```sh
# Seeding (edits existing tests in place from mock history):
go run ./cmd/lifecycle-agent seed -config test/extended/nextgen/seed-history.mock.json

# A single promotion (edit only, no PR):
DRY_RUN=1 hack/lifecycle-promote.sh \
  test/extended/tbr_health/check.go \
  openshift/conformance/parallel/candidate-01 candidate 0.991 420

# Unit tests for every rule:
go test ./pkg/test/extensions/lifecycle/... ./test/extended/nextgen/...
```
