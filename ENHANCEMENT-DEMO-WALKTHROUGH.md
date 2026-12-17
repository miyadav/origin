# Next Generation Test Suites — a working demo, start to finish

This is a single, shareable walkthrough of a hands-on demonstration of the
enhancement
[openshift/enhancements#2080 — Introduce Next Generation Test Suites](https://github.com/openshift/enhancements/pull/2080).

Everything here was built and landed as **real pull requests on forks only**
(`miyadav/origin`, `miyadav/release`). Nothing touches the real `openshift/*`
repositories. All data that would come from Sippy in production is **mocked** and
clearly labelled.

---

## The enhancement in one paragraph

Today a test picks a suite by a `[Suite:...]` string baked into its name, and its
failures block the *suite run* only if the author marked it `Blocking()` (the
per-test default). Separately — and this is a different concept — whole *jobs* are
marked blocking or informing in the release repo to decide what gates a payload.
The enhancement keeps that job-level concept and changes which suite each job
runs; what it replaces is the per-test, hand-managed lifecycle, with **four
ordered suites** — `candidate → active →
stable`, plus a pinned `minimal` — where a test declares membership once with a
small decorator, and a **scheduled agent promotes it forward on measured Sippy
evidence by opening pull requests** (a human always merges; tests are never
demoted). Membership becomes the *only* lifecycle knob.

---

## What the demo proves

1. The membership mechanism (decorator → label → suite selection) actually works.
2. Existing tests can be **seeded** into the right starting suite from history.
3. The agent can **promote** a test through every stage, as PRs it opens itself.
4. The **release repo** wires CI jobs to the new suite names.

---

## Chronological walkthrough

### Step 0 — Foundation (already in the base branch)

Before any demo PR, the base branch (`nextgen-base` on the fork) contains the
building blocks:

- **The decorator + selection mechanism** — `pkg/test/extensions/suitelabel`
  turns `ote.Suites("…/candidate-01")` into a Ginkgo label, and
  `pkg/testsuites/standard_suites.go` registers the five suites so each one
  selects its members by that label.
- **The decision rules** — `pkg/test/extensions/lifecycle` holds the pure,
  unit-tested logic: `SeedStage` (history-based seeding), `DecidePromotion`
  (candidate→active→stable thresholds), `WithinShardTolerance` (shard balancing).
- **The agent** — `cmd/lifecycle-agent` edits tests in place; the wrapper
  `hack/lifecycle-promote.sh` branches, commits, pushes to a fork and opens a PR
  (it never merges).

### Step 1 — Seed existing tests from history

**PR → https://github.com/miyadav/origin/pull/2**

The agent's one-time migration job. It reads each test's history (mocked) and
assigns a starting suite by the enhancement's rules. Three real origin tests,
in three different packages, were seeded:

| Test | Package | History (mock) | Seeded to |
|---|---|---|---|
| OCP-70369 bound SA tokens | apiserver | 99.1% over ≥2 releases | **stable** |
| OCP-10592 audit log files | cluster | 93.4% (below stable bar) | **active** |
| podman localsystem baseline | node | recently added | **candidate** |
| DNS `[Conformance]` | upstream | upstream conformance | **minimal — not edited** |

Notes:
- Tests seeded above `candidate` also **drop `ote.Informing()`**, matching the
  enhancement ("the agent removes Informing() when a test leaves candidate").
- The upstream `[Conformance]` test is reported as `minimal` but **not edited in
  place** — upstream tests are assigned centrally by `k8s-tests-ext`.
- The mock history lives in `test/extended/nextgen/seed-history.mock.json`.

### Step 2 — Wire a CI job to a lifecycle suite (the release side)

**PR → https://github.com/miyadav/release/pull/1**

The enhancement is a **two-repo change**: origin declares suite membership; the
**release repo** decides which suite each CI job runs. This PR adds a non-gating
`candidate` validation job (`TEST_SUITE=openshift/conformance/parallel/candidate-01`)
meant to run **alongside** the existing jobs, so coverage and runtime can be
compared before any cutover.

It is kept outside `ci-operator/config/` so it needs no prowgen regeneration and
affects no real job — it shows *what* the change looks like.

### Step 3 — Promote a test: candidate → active

**PR → https://github.com/miyadav/origin/pull/3**

Now the ongoing job. The agent read (mock) Sippy evidence — **99.1% pass rate
over 420 runs**, which clears the 95% bar — and opened a PR that rewrites the one
decorator line:

```
suitelabel.Suites("…/candidate-01")  →  suitelabel.Suites("…/active-01")
```

This PR was produced by actually running `hack/lifecycle-promote.sh`.

### Step 4 — Promote the same test: active → stable

**PR → https://github.com/miyadav/origin/pull/4**

The agent read **99.72% over 1337 runs**, clearing the 99.5% stable bar, and
opened the next PR:

```
suitelabel.Suites("…/active-01")  →  suitelabel.Suites("…/stable-01")
```

This PR is stacked on top of PR #3 so the full `candidate → active → stable`
journey of one test is visible as a chain.

---

## How the pieces line up with the enhancement

| Enhancement idea | Where it lives | Shown in |
|---|---|---|
| Declare membership with a decorator | `pkg/test/extensions/suitelabel` | every PR |
| Suites select members by label | `pkg/testsuites/standard_suites.go` | base branch |
| Seed existing tests from history | `lifecycle.SeedStage` | PR #2 (origin) |
| Promote on Sippy evidence | `lifecycle.DecidePromotion` | PRs #3, #4 (origin) |
| Agent opens PRs, never merges | `cmd/lifecycle-agent` + wrapper | PRs #3, #4 (origin) |
| Upstream tests assigned centrally | agent skips inline edit | PR #2 (origin) |
| Release wires jobs to suites | `demos/nextgen-lifecycle-suites/` | PR #1 (release) |

---

## Real vs mock (so reviewers know exactly what to trust)

- **Real and tested, no cluster needed:** the decorator/label/selection
  mechanism, and every decision rule in `pkg/test/extensions/lifecycle` (with
  table-driven unit tests). The in-source edits are real PR diffs.
- **Mock, clearly marked:** all pass rates, run counts and history
  (`seed-history.mock.json`, the promote flags, `sippy_stub.go`). Replace the
  stub with a real Sippy API client and nothing else changes.
- **Illustrative only:** the release-repo job block (shown outside
  `ci-operator/config/`).

---

## What this means in practice

- **Test authors:** the first-time migration is done *by the agent* as
  team-reviewed PRs — nobody hand-edits thousands of tests. After that, a new
  test simply starts in `candidate` (the author declares it, or the agent assigns
  it), and promotion is automatic from then on.
- **CI / release:** run the new suites alongside the old ones, compare, then
  repoint payload and presubmit jobs to `stable` + `minimal`. Existing job names
  stay; the old flat `openshift/conformance/parallel` suite and `[Suite:...]`
  strings are deprecated, then removed.
- **The lifecycle itself:** forward-only, evidence-based, and driven entirely by
  one decorator line per test.

---

## Reproduce locally

```sh
# Seeding (edits existing tests in place from mock history):
go run ./cmd/lifecycle-agent seed -config test/extended/nextgen/seed-history.mock.json

# One promotion, edit only (no push, no PR):
DRY_RUN=1 hack/lifecycle-promote.sh \
  test/extended/tbr_health/check.go \
  openshift/conformance/parallel/candidate-01 candidate 0.991 420

# Unit tests for every rule:
go test ./pkg/test/extensions/lifecycle/... ./test/extended/nextgen/...
```
