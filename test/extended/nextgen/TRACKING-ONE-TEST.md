# Tracking one test from binary → suite → lifecycle

This document follows a **single real test** all the way through the pipeline, so
you can see exactly where "which suite am I in?" and "do my failures block?" are
decided today, and how enhancement
[#2080](https://github.com/openshift/enhancements/pull/2080) changes that.

> **The model today (flat):** suite membership is encoded as `[Suite:...]`
> strings in test names, conformance is very large, and each test separately
> declares whether its failures block (OTE's `Informing()` / `Blocking()`
> lifecycle).
>
> **The enhancement (ordered lifecycle):** four ordered suites — `candidate`,
> `active`, `stable`, `minimal` — and suite membership is the *only* lifecycle
> concept. Each test declares the suites it belongs to directly in its metadata.
> Whether a failure matters is a property of *where a suite runs*, not a per-test
> flag. New tests start in `candidate`; a scheduled agent promotes them forward on
> measured evidence by opening PRs. Tests are never demoted.

---

## The test we are tracking

```
[sig-devex] check registry.redhat.io is available and samples operator can
import sample imagestreams run sample related validations
[apigroup:config.openshift.io][apigroup:image.openshift.io]
```

- Source: `test/extended/tbr_health/check.go`
- It is a **built-in origin test**, so its "OTE binary" is the origin
  `openshift-tests` binary itself (origin registers as the extension
  `openshift:payload:origin`).
- It was exercised in CI run
  `pull-ci-openshift-origin-main-e2e-gcp-ovn/2133240903861538816` (commit
  `172cace5d5`, job result **SUCCESS**). We cite that run as evidence below.

---

## The journey, stage by stage

### Stage 0 — Author declares membership (source code)

```go
g.It("run sample related validations [apigroup:config.openshift.io][apigroup:image.openshift.io]",
	suitelabel.Suites("openshift/conformance/parallel/candidate-01"), // ← the only lifecycle statement
	func() { ... })
```

- **Today:** the author would instead rely on the suite name being *appended*
  later, and would add `Informing()` or `Blocking()` to say whether failures
  block.
- **Enhancement:** the single `Suites(...)` decorator is the whole story. No
  lifecycle flag. `suitelabel.Suites("…/candidate-01")` returns a Ginkgo label
  `suite:openshift.conformance.parallel.candidate-01` (the `/` is encoded to `.`
  because Ginkgo forbids `/` in labels).

Code: `pkg/test/extensions/suitelabel/suitelabel.go`.

### Stage 1 — The binary turns the Ginkgo test into an OTE spec

When `openshift-tests` starts, it walks every Ginkgo test and builds an OTE
`ExtensionTestSpec`. The Ginkgo labels become the spec's label set:

```go
// vendor/.../openshift-tests-extension/pkg/ginkgo/util.go
testCase := &ext.ExtensionTestSpec{
	Name:   spec.Text(),
	Labels: sets.New[string](spec.Labels()...), // ← "suite:…candidate-01" lands here
	...
}
```

So the membership the author declared in Stage 0 is now carried as **spec
metadata**, exactly like the existing `Informing()`/`Blocking()` decorators ride
in as `Lifecycle:*` labels. This is the mechanical reason the enhancement's
"membership in metadata" idea works without new APIs.

Code: `pkg/test/extensions/binary.go:76` (`BuildExtensionTestSpecsFromOpenShiftGinkgoSuite`).

### Stage 2 — origin registers as an OTE extension and finishes the labels

```go
// pkg/test/extensions/binary.go
originExtension := &Extension{ Component: {Product:"openshift", Kind:"payload", Name:"origin"} }
...
addLabelsToSpecs(specs)   // adds [Serial] etc. as labels
appendSuiteNames(specs)   // ← TODAY: appends "[Suite:openshift/conformance/parallel]" to the NAME
```

This is the crux of the "flat model":

- **Today**, `appendSuiteNames` (`pkg/test/extensions/suites.go`) bakes the suite
  into the **test name string** (`[Suite:openshift/conformance/parallel]`). That
  string *is* the membership.
- **Enhancement / this PoC**, membership already exists as the
  `suite:…candidate-01` **label** from Stage 1, independent of the name. The name
  append becomes legacy baggage that can be retired.

> In the CI run, our test still shows the legacy `[Suite:openshift/conformance/parallel]`
> in its name (from `appendSuiteNames`) *and* carries the new label — proving the
> two models coexist during migration.

### Stage 3 — Suites are defined, and select their members

A suite is a name plus a selection rule (`Qualifiers`, CEL expressions evaluated
against the spec's fields, including the `labels` list):

```go
// TODAY (flat) — select by substring in the NAME
Qualifiers: []string{ "name.contains('[Suite:openshift/conformance/parallel')" }

// ENHANCEMENT (lifecycle) — select by LABEL  (pkg/testsuites/standard_suites.go)
{ Name: "openshift/conformance/parallel/candidate-01",
  Qualifiers: []string{ suitelabel.Qualifier("openshift/conformance/parallel/candidate-01") } }
//            => "suite:openshift.conformance.parallel.candidate-01" in labels
```

The CEL `labels` variable is exactly the set populated in Stage 1
(`vendor/.../extensiontests/spec.go`, `decls.NewVar("labels", …)`). So the
`candidate-01` suite now *owns* every test that declared it — our test included.

### Stage 4 — A job runs a suite; the test executes

A job invokes `openshift-tests run <suite>`. The binary filters all specs by that
suite's qualifiers and runs the matches.

- **CI evidence (this run):** the job ran `openshift/conformance/parallel`
  (Stable, parallelism 30). Our test ran and **passed in 1m47s**:
  ```
  passed: (1m47s) "... run sample related validations ... [Suite:openshift/conformance/parallel]"
  ```
  (`artifacts/.../e2e.log`, and `junit_e2e__…xml`).

### Stage 5 — "Do my failures block?" is answered

Open the test's JUnit record from the CI run:

```
<testcase name="[sig-devex] ... run sample related validations ..."
          lifecycle="blocking" source-image="tests" ...>
```

- **Today:** that `lifecycle="blocking"` is a **per-test property** — it came from
  a `Blocking()`/`Informing()` decision on the test itself. Two tests in the same
  job can disagree about whether they block.
- **Enhancement:** that attribute goes away as a per-test knob. Blocking-ness
  becomes a property of **which lifecycle suite the test is in and where that
  suite runs** — e.g. `candidate` runs only in dedicated periodics and never
  gates; `stable` runs on payloads and gates. Our test is in `candidate-01`, so
  by definition it is non-gating *because of where candidate runs*, not because
  someone flagged it.

### Stage 6 — The lifecycle agent promotes the test forward

A scheduled agent reads Sippy and decides, per test, whether to move it to the
next suite — then opens a PR that just changes the decorator argument.

The PoC implements the decision logic (`test/extended/nextgen/sippy_stub.go`);
the Sippy numbers behind it are **stubbed** (the one seam to production):

```
candidate (passRate 99.10%, 420 runs)  -> PROMOTE candidate -> active   (≥95% over ≥100 runs)
active    (passRate 99.72%, 1337 runs) -> PROMOTE active    -> stable   (≥99.5%)
minimal   (pinned)                     -> HOLD (never auto-promoted)
```

For our test, promotion means the agent opens a PR changing
`Suites("…/candidate-01")` → `Suites("…/active-NN")`. Nothing else moves. And
there is **no demotion path** — the agent only ever moves tests forward.

---

## Same test, two models, side by side

| Question | Today (flat) | Enhancement (lifecycle) — this PoC |
| --- | --- | --- |
| Where is membership stored? | `[Suite:…]` substring appended to the **name** (`appendSuiteNames`) | `suite:…candidate-01` **label** from the `Suites()` decorator |
| How does a suite pick it up? | CEL `name.contains('[Suite:…')` | CEL `"suite:…candidate-01" in labels` |
| Which suite is it in? | one giant `openshift/conformance/parallel` | an ordered lifecycle suite: `candidate-01` |
| Do its failures block? | per-test `lifecycle="blocking"` flag on the test | decided by **where `candidate` runs**, not a flag |
| How does status change? | manual edits to names/flags | agent opens a PR flipping the decorator arg, on Sippy evidence |
| Can it move backward? | n/a | **never demoted** |

---

## What the CI run actually proves (and doesn't)

Proven in `…/2133240903861538816` (commit `172cace5d5`, SUCCESS):

- ✅ The `Suites()` decorator and its label encoding are real: the binary built
  the Ginkgo tree and ran the test with the `suite:…` label attached, with no
  "invalid label" panic — so Stages 0–1 happened in the real binary.
- ✅ The test executed and passed (Stage 4), carrying `lifecycle="blocking"`
  (Stage 5 anchor).

Not driven by this job (honest scope):

- ⚠️ This job ran the legacy `openshift/conformance/parallel` suite, so the test
  was pulled in via the name-append, **not** via the `candidate-01` label
  qualifier. The label→suite selection of Stage 3 is proven by the unit test
  (`pkg/testsuites/nextgen_suites_test.go`), not by this run. A job configured to
  run `--suite openshift/conformance/parallel/candidate-01` would exercise it
  directly.
- 🎭 Stage 6 (the agent) is demonstrated by the PoC's decision logic over
  **stubbed** Sippy data; the agent does not actually open PRs here.
