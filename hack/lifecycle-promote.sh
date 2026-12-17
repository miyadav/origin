#!/usr/bin/env bash
#
# lifecycle-promote.sh — PoC wrapper around `lifecycle-agent promote`
# (openshift/enhancements#2080).
#
# The enhancement's scheduled agent "opens promotion PRs ... never merges". This
# script is that outer loop: it runs the in-source edit (lifecycle-agent, which
# applies the Sippy-evidence promotion rules), then creates a branch, commits,
# pushes to a FORK, and opens a pull request. It never merges.
#
# All Sippy numbers are passed in as MOCK flags; in production the agent reads
# them from Sippy / Component Readiness.
#
# Usage:
#   FORK_REMOTE=origin BASE_BRANCH=nextgen-base FORK_REPO=miyadav/origin \
#     hack/lifecycle-promote.sh <file> <current-suite> <stage> <pass-rate> <runs> [to-suite]
#
# Env:
#   FORK_REMOTE  git remote that points at your fork           (default: origin)
#   BASE_BRANCH  branch the PR is opened against               (default: nextgen-base)
#   FORK_REPO    owner/name of the fork for `gh pr create`     (default: miyadav/origin)
#   DRY_RUN      if set to 1, do the edit + commit but skip push and PR
set -euo pipefail

FORK_REMOTE="${FORK_REMOTE:-origin}"
BASE_BRANCH="${BASE_BRANCH:-nextgen-base}"
FORK_REPO="${FORK_REPO:-miyadav/origin}"
DRY_RUN="${DRY_RUN:-0}"

if [[ $# -lt 5 ]]; then
  echo "usage: $0 <file> <current-suite> <stage> <pass-rate> <runs> [to-suite]" >&2
  exit 2
fi
FILE="$1"; SUITE="$2"; STAGE="$3"; PASS_RATE="$4"; RUNS="$5"; TO_SUITE="${6:-}"

REPO_ROOT="$(git rev-parse --show-toplevel)"
cd "$REPO_ROOT"

# Run the agent. It edits FILE in place and prints TO_SUITE=... when it promotes;
# it exits 3 (HOLD) when the evidence does not clear the bar, so we stop quietly.
set +e
OUT="$(go run ./cmd/lifecycle-agent promote \
  -file "$FILE" -suite "$SUITE" -stage "$STAGE" \
  -pass-rate "$PASS_RATE" -runs "$RUNS" ${TO_SUITE:+-to-suite "$TO_SUITE"})"
RC=$?
set -e
echo "$OUT"
if [[ $RC -eq 3 ]]; then
  echo "agent decided HOLD; no PR opened."
  exit 0
fi
[[ $RC -ne 0 ]] && exit $RC

RESOLVED_TO_SUITE="$(sed -n 's/^TO_SUITE=//p' <<<"$OUT")"
TO_STAGE="$(basename "$RESOLVED_TO_SUITE" | sed 's/-[0-9]*$//')"
BRANCH="promote-$(basename "$FILE" .go)-${STAGE}-to-${TO_STAGE}"

gofmt -w "$FILE"

git checkout -b "$BRANCH" "$BASE_BRANCH"
git add "$FILE"
git commit -m "Promote $(basename "$FILE" .go) from ${STAGE} to ${TO_STAGE}

The lifecycle agent read (mock) Sippy evidence (passRate=${PASS_RATE}, runs=${RUNS})
and promoted this test by rewriting its suite decorator:
  suitelabel.Suites(\"${SUITE}\") -> suitelabel.Suites(\"${RESOLVED_TO_SUITE}\")

Mirrors openshift/enhancements#2080: the agent opens the PR, humans merge it.

Co-Authored-By: Claude Opus 4.8 <noreply@anthropic.com>"

if [[ "$DRY_RUN" == "1" ]]; then
  echo "DRY_RUN=1: committed on $BRANCH, skipping push and PR."
  exit 0
fi

git push -u "$FORK_REMOTE" "$BRANCH"
gh pr create --repo "$FORK_REPO" --base "$BASE_BRANCH" --head "$BRANCH" \
  --title "Promote $(basename "$FILE" .go): ${STAGE} -> ${TO_STAGE}" \
  --body "Automated promotion PR from the lifecycle agent (PoC for openshift/enhancements#2080).

**Evidence (MOCK Sippy):** passRate=${PASS_RATE}, runs=${RUNS}, current stage=${STAGE}

**Edit:** \`suitelabel.Suites(\"${SUITE}\")\` -> \`suitelabel.Suites(\"${RESOLVED_TO_SUITE}\")\`

The agent never merges; a human reviews and merges, exactly as the enhancement describes.

🤖 Generated with [Claude Code](https://claude.com/claude-code)"
