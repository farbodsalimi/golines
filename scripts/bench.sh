#!/usr/bin/env bash
#
# End-to-end wall-clock benchmark for the golines CLI.
#
# Builds the current working tree into a binary, then times it against a large
# corpus of real Go files. This is the primary signal for the parallel-walk and
# base-formatter optimizations, since those live outside the unit-benchmarkable
# Shorten() function.
#
# Usage:
#   scripts/bench.sh [corpus_dir] [iterations]
#
#   corpus_dir   Directory of Go files to format. Default: $(go env GOROOT)/src
#   iterations   Number of timed runs. Default: 5
#
# Modes:
#   By default runs with -l (list-files): read-only, no mutation, so every
#   iteration sees identical input and timings are directly comparable. This
#   exercises the walk + parse + format hot paths without the file write.
#
#   Set BENCH_WRITE=1 to benchmark the -w (write) path instead. Each iteration
#   copies the corpus into a fresh temp dir first so the work is identical every
#   run; the copy is not included in the timed region.
#
# Comparing before/after: run this on `main`, note the min, then run it on your
# branch and compare. The min across iterations is the most stable number
# (least perturbed by background noise).
set -euo pipefail

cd "$(dirname "$0")/.."

CORPUS="${1:-$(go env GOROOT)/src}"
ITERS="${2:-5}"
WRITE="${BENCH_WRITE:-0}"

if [[ ! -d "$CORPUS" ]]; then
	echo "corpus dir not found: $CORPUS" >&2
	exit 1
fi

BIN="$(mktemp -d)/golines"
echo "building current tree -> $BIN"
go build -o "$BIN" .

NFILES="$(find "$CORPUS" -name '*.go' | wc -l | tr -d ' ')"
echo "corpus:     $CORPUS ($NFILES .go files)"
echo "iterations: $ITERS"
echo "mode:       $([[ "$WRITE" == "1" ]] && echo '-w (write)' || echo '-l (list, read-only)')"
echo

# time_run <args...> prints elapsed seconds (float) for one invocation.
time_run() {
	local start end
	start="$(python3 -c 'import time; print(time.monotonic())')"
	"$@" >/dev/null 2>&1 || true
	end="$(python3 -c 'import time; print(time.monotonic())')"
	python3 -c "print(f'{$end - $start:.3f}')"
}

declare -a TIMES
for ((i = 1; i <= ITERS; i++)); do
	if [[ "$WRITE" == "1" ]]; then
		work="$(mktemp -d)"
		cp -R "$CORPUS/." "$work/"
		t="$(time_run "$BIN" -w "$work")"
		rm -rf "$work"
	else
		t="$(time_run "$BIN" -l "$CORPUS")"
	fi
	TIMES+=("$t")
	printf '  run %-2d  %ss\n' "$i" "$t"
done

echo
printf '%s\n' "${TIMES[@]}" | python3 -c '
import sys
xs = sorted(float(l) for l in sys.stdin)
n = len(xs)
mean = sum(xs) / n
mid = xs[n // 2] if n % 2 else (xs[n // 2 - 1] + xs[n // 2]) / 2
print(f"min {xs[0]:.3f}s   median {mid:.3f}s   mean {mean:.3f}s   max {xs[-1]:.3f}s")
'
