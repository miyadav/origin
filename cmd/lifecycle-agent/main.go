// Command lifecycle-agent is a standalone proof-of-concept of the scheduled
// "lifecycle agent" described in the Next Generation Test Suites enhancement
// (openshift/enhancements#2080).
//
// The enhancement's agent walks each registered OTE repository's source and, on
// each run, (1) seeds existing tests into a starting suite from history and
// (2) opens promotion PRs for tests whose Sippy pass rate clears the next bar.
// This binary performs the in-source edits for both jobs against this repository;
// the surrounding git branch/commit/push and `gh pr create` are done by the
// companion wrapper hack/lifecycle-promote.sh, exactly mirroring "the agent never
// merges, it only opens PRs".
//
// All pass-rate / history numbers are MOCK inputs here (flags for promote, a JSON
// config for seed). In production they come from Sippy and Component Readiness;
// the decision rules themselves live in pkg/test/extensions/lifecycle and are
// used unchanged.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/openshift/origin/pkg/test/extensions/lifecycle"
)

const (
	suitelabelImport = `"github.com/openshift/origin/pkg/test/extensions/suitelabel"`
	suiteBase        = "openshift/conformance/parallel"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "seed":
		runSeed(os.Args[2:])
	case "promote":
		runPromote(os.Args[2:])
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `lifecycle-agent: PoC for openshift/enhancements#2080

Usage:
  lifecycle-agent seed    -config <file.json>
  lifecycle-agent promote -file <path> -suite <current-suite> -stage <candidate|active> -pass-rate <f> -runs <n> [-to-suite <suite>]`)
	os.Exit(2)
}

// ---- seed ------------------------------------------------------------------

// seedConfig is the MOCK history input. Each target names a test's source file,
// a unique substring of its g.It title, and the historical stats the seeding
// rules read (which Sippy/Component Readiness would supply in production).
type seedConfig struct {
	Targets []struct {
		File       string                 `json:"file"`
		ItContains string                 `json:"itContains"`
		History    lifecycle.HistoryStats `json:"history"`
	} `json:"targets"`
}

// shardForStage maps a seed stage to the concrete registered suite a test joins.
func shardForStage(s lifecycle.Stage) string {
	switch s {
	case lifecycle.StageCandidate:
		return suiteBase + "/candidate-01"
	case lifecycle.StageActive:
		return suiteBase + "/active-01"
	case lifecycle.StageStable:
		return suiteBase + "/stable-01"
	default: // minimal
		return suiteBase + "/minimal"
	}
}

func runSeed(args []string) {
	var configPath string
	parseFlags(args, map[string]*string{"-config": &configPath})
	if configPath == "" {
		fatal("seed: -config is required")
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		fatal("seed: reading config: %v", err)
	}
	var cfg seedConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		fatal("seed: parsing config: %v", err)
	}

	fmt.Println("lifecycle-agent seed: assigning existing tests from history (openshift/enhancements#2080)")
	fmt.Println(strings.Repeat("-", 96))
	for _, t := range cfg.Targets {
		decision := lifecycle.SeedStage(t.History)
		suite := shardForStage(decision.Stage)

		// Upstream [Conformance] tests seed to minimal but are assigned centrally
		// by k8s-tests-ext, not edited in place. Mirror that: report, do not edit.
		if t.History.UpstreamConformance {
			fmt.Printf("SKIP  %-55s -> %-9s (central, no inline edit)\n", short(t.ItContains), decision.Stage)
			fmt.Printf("        reason: %s\n", decision.Reason)
			continue
		}

		// Seeding a test above candidate takes it out of the informing set, so
		// strip ote.Informing() too, matching the enhancement: "the agent removes
		// Informing() when promoting a test out of candidate".
		removeInforming := decision.Stage == lifecycle.StageActive || decision.Stage == lifecycle.StageStable
		if err := insertDecorator(t.File, t.ItContains, suite, removeInforming); err != nil {
			fatal("seed: %s: %v", t.File, err)
		}
		fmt.Printf("SEED  %-55s -> %-9s  %s\n", short(t.ItContains), decision.Stage, suite)
		fmt.Printf("        file  : %s\n", t.File)
		fmt.Printf("        reason: %s\n", decision.Reason)
	}
	fmt.Println(strings.Repeat("-", 96))
	fmt.Println("done. run gofmt -w on the edited files (the wrapper script does this).")
}

// ---- promote ---------------------------------------------------------------

func runPromote(args []string) {
	var file, suite, stage, passRateStr, runsStr, toSuite string
	parseFlags(args, map[string]*string{
		"-file": &file, "-suite": &suite, "-stage": &stage,
		"-pass-rate": &passRateStr, "-runs": &runsStr, "-to-suite": &toSuite,
	})
	if file == "" || suite == "" || stage == "" || passRateStr == "" || runsStr == "" {
		fatal("promote: -file, -suite, -stage, -pass-rate and -runs are required")
	}

	stats := lifecycle.SippyTestStats{
		CurrentStage: lifecycle.Stage(stage),
		Shard:        suite,
		PassRate:     mustFloat(passRateStr),
		Runs:         mustInt(runsStr),
	}
	decision := lifecycle.DecidePromotion(stats)

	fmt.Println("lifecycle-agent promote: applying Sippy-evidence promotion rules (openshift/enhancements#2080)")
	fmt.Println(strings.Repeat("-", 96))
	fmt.Printf("test file   : %s\n", file)
	fmt.Printf("current suite: %s\n", suite)
	fmt.Printf("sippy (mock): passRate=%.4f runs=%d stage=%s\n", stats.PassRate, stats.Runs, stats.CurrentStage)

	if !decision.Promote {
		fmt.Printf("DECISION    : HOLD at %s (%s)\n", decision.FromStage, decision.Reason)
		fmt.Println(strings.Repeat("-", 96))
		// Exit non-zero so the wrapper does not open a no-op PR.
		os.Exit(3)
	}

	if toSuite == "" {
		toSuite = suiteBase + "/" + string(decision.ToStage) + "-01"
	}
	if err := replaceSuite(file, suite, toSuite); err != nil {
		fatal("promote: %v", err)
	}
	fmt.Printf("DECISION    : PROMOTE %s -> %s (%s)\n", decision.FromStage, decision.ToStage, decision.Reason)
	fmt.Printf("edit        : suitelabel.Suites(%q) -> suitelabel.Suites(%q)\n", suite, toSuite)
	fmt.Println(strings.Repeat("-", 96))
	// Emit the target suite so the wrapper can name the branch/PR.
	fmt.Printf("TO_SUITE=%s\n", toSuite)
}

// ---- source editing --------------------------------------------------------

// insertDecorator adds suitelabel.Suites(<suite>) to the g.It whose title
// contains itContains, and ensures the suitelabel import is present. It is
// idempotent: if the decorator is already present on that g.It, it is left alone.
func insertDecorator(file, itContains, suite string, removeInforming bool) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	src := string(data)

	lines := strings.Split(src, "\n")
	idx := -1
	for i, ln := range lines {
		if strings.Contains(ln, "g.It(\"") && strings.Contains(ln, itContains) {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("no g.It containing %q", itContains)
	}

	decorator := fmt.Sprintf("suitelabel.Suites(%q)", suite)
	// Idempotency: skip if this g.It already carries the decorator nearby.
	if idx+1 < len(lines) && strings.Contains(lines[idx+1], decorator) {
		return ensureImport(file)
	}

	// Optionally drop ote.Informing() from this g.It's decorator list (within a
	// few lines of the g.It), since a test seeded above candidate is no longer
	// informing.
	if removeInforming {
		for i := idx; i < idx+6 && i < len(lines); i++ {
			if strings.Contains(lines[i], "ote.Informing()") {
				lines[i] = strings.Replace(lines[i], "ote.Informing(), ", "", 1)
				lines[i] = strings.Replace(lines[i], "ote.Informing(),", "", 1)
				if strings.TrimSpace(lines[i]) == "" {
					lines = append(lines[:i], lines[i+1:]...)
				}
				break
			}
		}
	}

	indent := leadingWhitespace(lines[idx]) + "\t"
	// Insert the decorator right after the title's closing `",`.
	line := lines[idx]
	end := strings.Index(line, "\",")
	if end == -1 {
		return fmt.Errorf("could not find end of g.It title on line: %s", line)
	}
	cut := end + len("\",")
	newLine := line[:cut] + "\n" + indent + decorator + "," + line[cut:]
	lines[idx] = newLine

	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return err
	}
	return ensureImport(file)
}

// replaceSuite rewrites suitelabel.Suites("<from>") to "<to>" in file. Used by
// promote to move a single test forward one stage.
func replaceSuite(file, from, to string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	fromCall := fmt.Sprintf("suitelabel.Suites(%q)", from)
	toCall := fmt.Sprintf("suitelabel.Suites(%q)", to)
	src := string(data)
	if !strings.Contains(src, fromCall) {
		return fmt.Errorf("%s does not contain %s", file, fromCall)
	}
	src = strings.Replace(src, fromCall, toCall, 1)
	return os.WriteFile(file, []byte(src), 0o644)
}

// ensureImport adds the suitelabel import to file's first import block if absent.
// gofmt (run by the wrapper) sorts the block afterwards.
func ensureImport(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	src := string(data)
	if strings.Contains(src, suitelabelImport) {
		return nil
	}
	marker := "import (\n"
	i := strings.Index(src, marker)
	if i == -1 {
		return fmt.Errorf("%s: no parenthesized import block to extend", file)
	}
	at := i + len(marker)
	src = src[:at] + "\t" + suitelabelImport + "\n" + src[at:]
	return os.WriteFile(file, []byte(src), 0o644)
}

// ---- small helpers ---------------------------------------------------------

func leadingWhitespace(s string) string {
	return s[:len(s)-len(strings.TrimLeft(s, " \t"))]
}

func short(s string) string {
	if len(s) > 55 {
		return s[:52] + "..."
	}
	return s
}

// parseFlags is a tiny positional flag parser: -key value pairs only.
func parseFlags(args []string, into map[string]*string) {
	for i := 0; i+1 < len(args); i += 2 {
		if dst, ok := into[args[i]]; ok {
			*dst = args[i+1]
		} else {
			fatal("unknown flag %q", args[i])
		}
	}
}

func mustFloat(s string) float64 {
	var f float64
	if _, err := fmt.Sscanf(s, "%g", &f); err != nil {
		fatal("not a number: %q", s)
	}
	return f
}

func mustInt(s string) int {
	var n int
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil {
		fatal("not an integer: %q", s)
	}
	return n
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "lifecycle-agent: "+format+"\n", a...)
	os.Exit(1)
}
