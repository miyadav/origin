package nextgen

import (
	"time"

	"github.com/openshift/origin/pkg/test/extensions/lifecycle"
)

// This file is the STUB for the data the Next Generation Test Suites enhancement
// (openshift/enhancements#2080) expects to read from Sippy.
//
// The promotion rules and stage definitions live in the dependency-free package
// github.com/openshift/origin/pkg/test/extensions/lifecycle, which both these
// e2e demo specs and the standalone cmd/lifecycle-agent import. This file only
// provides the hard-coded sample Sippy responses and a thin SippyClient so the
// e2e narration has data to show. Replace stubSippyClient with a real client
// against the Sippy API (sippy.dptools.openshift.org) and the rest stays as-is.

// Re-export the shared lifecycle types/consts/functions under the names the demo
// specs already use, so the single source of truth stays in the lifecycle
// package while this package reads naturally.
type (
	LifecycleStage    = lifecycle.Stage
	SippyTestStats    = lifecycle.SippyTestStats
	PromotionDecision = lifecycle.PromotionDecision
)

const (
	StageCandidate = lifecycle.StageCandidate
	StageActive    = lifecycle.StageActive
	StageStable    = lifecycle.StageStable
	StageMinimal   = lifecycle.StageMinimal
)

// DecidePromotion and WithinShardTolerance are the pure rules from the lifecycle
// package, surfaced here for the demo specs.
var (
	DecidePromotion      = lifecycle.DecidePromotion
	WithinShardTolerance = lifecycle.WithinShardTolerance
)

// SippyClient abstracts the Sippy query so the lifecycle logic can be unit
// tested and so a real HTTP implementation can be dropped in later.
type SippyClient interface {
	StatsForTest(testName string) (SippyTestStats, bool)
}

// stubSippyClient is hard-coded sample data. TODO: replace with a real Sippy API
// client; the method signature is all the rest of the code depends on.
type stubSippyClient struct {
	data map[string]SippyTestStats
}

// newStubSippyClient returns a SippyClient preloaded with representative numbers
// for the demo tests: one candidate ready to promote, one active not yet stable,
// and one minimal (pinned).
func newStubSippyClient() SippyClient {
	return &stubSippyClient{data: map[string]SippyTestStats{
		candidateTestName: {
			TestName:       candidateTestName,
			CurrentStage:   StageCandidate,
			Shard:          "openshift/conformance/parallel/candidate-01",
			PassRate:       0.991, // clears the 0.95 active bar, not yet the 0.995 stable bar
			Runs:           420,
			AverageRuntime: 32 * time.Second,
		},
		activeTestName: {
			TestName:       activeTestName,
			CurrentStage:   StageActive,
			Shard:          "openshift/conformance/parallel/active-02",
			PassRate:       0.9972, // clears the 0.995 stable bar
			Runs:           1337,
			AverageRuntime: 88 * time.Second,
		},
		minimalTestName: {
			TestName:       minimalTestName,
			CurrentStage:   StageMinimal,
			Shard:          "openshift/conformance/parallel/minimal",
			PassRate:       0.9999,
			Runs:           9001,
			AverageRuntime: 4 * time.Second,
		},
	}}
}

func (c *stubSippyClient) StatsForTest(testName string) (SippyTestStats, bool) {
	s, ok := c.data[testName]
	return s, ok
}
