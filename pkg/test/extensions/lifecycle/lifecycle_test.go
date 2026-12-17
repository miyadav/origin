package lifecycle

import (
	"testing"
	"time"
)

// TestDecidePromotion exercises the pure promotion logic that consumes Sippy
// data, so the lifecycle rules are verifiable without a cluster.
func TestDecidePromotion(t *testing.T) {
	tests := []struct {
		name        string
		stats       SippyTestStats
		wantPromote bool
		wantTo      Stage
	}{
		{
			name:        "candidate above active bar with enough runs promotes to active",
			stats:       SippyTestStats{CurrentStage: StageCandidate, PassRate: 0.96, Runs: 200},
			wantPromote: true,
			wantTo:      StageActive,
		},
		{
			name:        "candidate above bar but too few runs holds",
			stats:       SippyTestStats{CurrentStage: StageCandidate, PassRate: 0.99, Runs: 10},
			wantPromote: false,
		},
		{
			name:        "candidate below active bar holds",
			stats:       SippyTestStats{CurrentStage: StageCandidate, PassRate: 0.80, Runs: 500},
			wantPromote: false,
		},
		{
			name:        "active above stable bar promotes to stable",
			stats:       SippyTestStats{CurrentStage: StageActive, PassRate: 0.996, Runs: 500},
			wantPromote: true,
			wantTo:      StageStable,
		},
		{
			name:        "active below stable bar holds",
			stats:       SippyTestStats{CurrentStage: StageActive, PassRate: 0.98, Runs: 500},
			wantPromote: false,
		},
		{
			name:        "minimal is pinned and never promotes",
			stats:       SippyTestStats{CurrentStage: StageMinimal, PassRate: 1.0, Runs: 9000},
			wantPromote: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DecidePromotion(tc.stats)
			if got.Promote != tc.wantPromote {
				t.Fatalf("Promote = %v, want %v (reason: %s)", got.Promote, tc.wantPromote, got.Reason)
			}
			if tc.wantPromote && got.ToStage != tc.wantTo {
				t.Errorf("ToStage = %q, want %q", got.ToStage, tc.wantTo)
			}
		})
	}
}

// TestWithinShardTolerance verifies the ~10% shard-runtime balancing check that
// the agent uses to decide whether to rebalance shards.
func TestWithinShardTolerance(t *testing.T) {
	mean := 100 * time.Second
	tests := []struct {
		name  string
		shard time.Duration
		want  bool
	}{
		{"exactly on mean", 100 * time.Second, true},
		{"within +10%", 109 * time.Second, true},
		{"within -10%", 91 * time.Second, true},
		{"over +10%", 120 * time.Second, false},
		{"under -10%", 80 * time.Second, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := WithinShardTolerance(tc.shard, mean); got != tc.want {
				t.Errorf("WithinShardTolerance(%s, %s) = %v, want %v", tc.shard, mean, got, tc.want)
			}
		})
	}
}

// TestSeedStage verifies the history-based seeding rules from the enhancement's
// Migration section, including rule precedence.
func TestSeedStage(t *testing.T) {
	tests := []struct {
		name  string
		hist  HistoryStats
		want  Stage
	}{
		{
			name: "upstream conformance seeds to minimal",
			hist: HistoryStats{UpstreamConformance: true, PassRate: 0.5},
			want: StageMinimal,
		},
		{
			name: "informing test seeds to candidate even with high pass rate",
			hist: HistoryStats{Informing: true, PassRate: 0.999, ReleasesSinceFirstSeen: 5},
			want: StageCandidate,
		},
		{
			name: "recently added test seeds to candidate",
			hist: HistoryStats{RecentlyAdded: true, PassRate: 0.999, ReleasesSinceFirstSeen: 4},
			want: StageCandidate,
		},
		{
			name: "gating conformance meeting the stable bar seeds to stable",
			hist: HistoryStats{PassRate: 0.991, ReleasesSinceFirstSeen: 4},
			want: StageStable,
		},
		{
			name: "meets pass rate but too few releases seeds to active",
			hist: HistoryStats{PassRate: 0.991, ReleasesSinceFirstSeen: 1},
			want: StageActive,
		},
		{
			name: "meets bar but has a per-variant regression seeds to active",
			hist: HistoryStats{PassRate: 0.991, ReleasesSinceFirstSeen: 4, HasPerVariantRegression: true},
			want: StageActive,
		},
		{
			name: "low pass rate seeds to active",
			hist: HistoryStats{PassRate: 0.90, ReleasesSinceFirstSeen: 4},
			want: StageActive,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SeedStage(tc.hist); got.Stage != tc.want {
				t.Errorf("SeedStage() = %q, want %q (reason: %s)", got.Stage, tc.want, got.Reason)
			}
		})
	}
}
