// Package lifecycle holds the pure, dependency-free lifecycle logic for the
// "Introduce Next Generation Test Suites" enhancement (openshift/enhancements#2080).
//
// It is deliberately free of Ginkgo, the e2e framework and any I/O so that both
// the e2e demonstration specs (test/extended/nextgen) and the standalone
// promotion/seeding agent (cmd/lifecycle-agent) can import the exact same rules.
// That keeps a single source of truth for:
//
//   - Seeding: the one-time, history-based assignment of existing tests to a
//     starting suite (SeedStage), run before the agent begins any promotion.
//   - Promotion: the ongoing, Sippy-evidence-based forward movement of a test
//     through candidate -> active -> stable (DecidePromotion).
//   - Shard balancing: the ~10% runtime tolerance check (WithinShardTolerance).
//
// All numbers that would come from Sippy / Component Readiness in production are
// supplied by the caller, so this package is fully unit testable.
package lifecycle

import (
	"fmt"
	"time"
)

// Stage is one of the ordered next-gen suite stages a test moves through.
type Stage string

const (
	StageCandidate Stage = "candidate"
	StageActive    Stage = "active"
	StageStable    Stage = "stable"
	// StageMinimal is special: minimal tests are core GA functionality and are
	// pinned there, never auto-promoted.
	StageMinimal Stage = "minimal"
)

// Promotion thresholds, taken from the enhancement.
const (
	// activePromotionPassRate gates candidate -> active (the "informing" bar).
	activePromotionPassRate = 0.95
	// stablePromotionPassRate gates active -> stable (the "blocking" bar, 99.5%).
	stablePromotionPassRate = 0.995
	// minRunsForPromotion is the minimum Sippy sample size before any promotion
	// is trusted.
	minRunsForPromotion = 100
	// shardRuntimeTolerance is the allowed per-shard runtime variance (~10%).
	shardRuntimeTolerance = 0.10
)

// History-based seeding thresholds, taken verbatim from the enhancement's
// Migration section: a test seeds straight to stable when it has a historical
// pass rate >= 98% over at least 2 OCP releases with no per-variant regression.
const (
	seedStableMinPassRate = 0.98
	seedStableMinReleases = 2
)

// SippyTestStats is the subset of Sippy data the promotion logic needs.
type SippyTestStats struct {
	TestName       string
	CurrentStage   Stage
	Shard          string        // e.g. "openshift/conformance/parallel/active-02"
	PassRate       float64       // 0.0..1.0 over the sample window
	Runs           int           // sample size behind PassRate
	AverageRuntime time.Duration // mean wall-clock per run
}

// PromotionDecision is the recommendation the agent would act on.
type PromotionDecision struct {
	Promote   bool
	FromStage Stage
	ToStage   Stage
	Reason    string
}

// DecidePromotion applies the enhancement's promotion rules to one test's Sippy
// stats. It is pure (no I/O), so it is directly unit testable.
func DecidePromotion(s SippyTestStats) PromotionDecision {
	switch s.CurrentStage {
	case StageMinimal:
		return PromotionDecision{Reason: "minimal is core GA functionality; pinned, never auto-promoted"}

	case StageCandidate:
		if s.Runs < minRunsForPromotion {
			return PromotionDecision{FromStage: StageCandidate, Reason: fmt.Sprintf(
				"insufficient sample: %d runs < %d required", s.Runs, minRunsForPromotion)}
		}
		if s.PassRate >= activePromotionPassRate {
			return PromotionDecision{
				Promote: true, FromStage: StageCandidate, ToStage: StageActive,
				Reason: fmt.Sprintf("pass rate %.2f%% >= %.2f%% over %d runs",
					s.PassRate*100, activePromotionPassRate*100, s.Runs),
			}
		}
		return PromotionDecision{FromStage: StageCandidate, Reason: fmt.Sprintf(
			"pass rate %.2f%% < %.2f%% active bar", s.PassRate*100, activePromotionPassRate*100)}

	case StageActive:
		if s.Runs < minRunsForPromotion {
			return PromotionDecision{FromStage: StageActive, Reason: fmt.Sprintf(
				"insufficient sample: %d runs < %d required", s.Runs, minRunsForPromotion)}
		}
		if s.PassRate >= stablePromotionPassRate {
			return PromotionDecision{
				Promote: true, FromStage: StageActive, ToStage: StageStable,
				Reason: fmt.Sprintf("pass rate %.4f%% >= %.2f%% stable bar over %d runs",
					s.PassRate*100, stablePromotionPassRate*100, s.Runs),
			}
		}
		return PromotionDecision{FromStage: StageActive, Reason: fmt.Sprintf(
			"pass rate %.4f%% < %.2f%% stable bar", s.PassRate*100, stablePromotionPassRate*100)}

	default: // StageStable or unknown
		return PromotionDecision{FromStage: s.CurrentStage, Reason: "already at terminal stage"}
	}
}

// WithinShardTolerance reports whether a shard whose total runtime is shardTotal
// stays within shardRuntimeTolerance of the mean shard runtime. The agent uses
// this to decide whether shards need rebalancing.
func WithinShardTolerance(shardTotal, meanShardTotal time.Duration) bool {
	if meanShardTotal <= 0 {
		return true
	}
	drift := float64(shardTotal-meanShardTotal) / float64(meanShardTotal)
	if drift < 0 {
		drift = -drift
	}
	return drift <= shardRuntimeTolerance
}

// HistoryStats is the per-test historical picture the seeding step reads. In
// production these come from Sippy / Component Readiness history; here they are
// supplied by the caller (mock data in the demo).
type HistoryStats struct {
	TestName string
	// UpstreamConformance is true for in-tree Kubernetes tests carrying the
	// upstream [Conformance] label. These seed to minimal and, per the
	// enhancement, are assigned centrally by k8s-tests-ext rather than edited
	// in place.
	UpstreamConformance bool
	// Informing is true if the test currently runs as Informing() (non-gating).
	Informing bool
	// RecentlyAdded is true for tests that have not yet proven themselves.
	RecentlyAdded bool
	// PassRate, ReleasesSinceFirstSeen and HasPerVariantRegression together form
	// the historical "stable bar".
	PassRate                float64
	ReleasesSinceFirstSeen  int
	HasPerVariantRegression bool
}

// SeedDecision is the starting-suite assignment the seeding agent would write.
type SeedDecision struct {
	Stage  Stage
	Reason string
}

// SeedStage applies the enhancement's Migration seeding rules, in the order the
// enhancement lists them, to assign one existing test its starting suite:
//
//   - upstream [Conformance] tests        -> minimal (assigned centrally)
//   - Informing() or recently-added tests -> candidate (not yet proven)
//   - historical stable bar met           -> stable (>=98% over >=2 releases,
//     no per-variant regression; includes today's gating conformance tests)
//   - everything else                     -> active
func SeedStage(h HistoryStats) SeedDecision {
	switch {
	case h.UpstreamConformance:
		return SeedDecision{Stage: StageMinimal,
			Reason: "upstream [Conformance] test seeds to minimal (assigned centrally by k8s-tests-ext)"}

	case h.Informing || h.RecentlyAdded:
		reason := "Informing() test is not yet trusted to gate"
		if h.RecentlyAdded {
			reason = "recently-added test has not yet proven itself"
		}
		return SeedDecision{Stage: StageCandidate, Reason: reason + "; seeds to candidate"}

	case h.PassRate >= seedStableMinPassRate &&
		h.ReleasesSinceFirstSeen >= seedStableMinReleases &&
		!h.HasPerVariantRegression:
		return SeedDecision{Stage: StageStable, Reason: fmt.Sprintf(
			"meets historical stable bar: pass rate %.2f%% >= %.0f%% over %d releases (>= %d), no per-variant regression",
			h.PassRate*100, seedStableMinPassRate*100, h.ReleasesSinceFirstSeen, seedStableMinReleases)}

	default:
		return SeedDecision{Stage: StageActive, Reason: fmt.Sprintf(
			"does not meet stable bar (pass rate %.2f%%, %d releases, regression=%v); seeds to active",
			h.PassRate*100, h.ReleasesSinceFirstSeen, h.HasPerVariantRegression)}
	}
}
