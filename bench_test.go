package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// benchConfig returns a Shortener config that isolates golines' own shortening
// logic from the base formatter: it pins the formatter to gofmt's in-process
// library path (see Shortener.formatSrc) so benchmark numbers don't include
// subprocess spawn cost. The end-to-end script (scripts/bench.sh) measures the
// real formatter cost instead.
func benchConfig() ShortenerConfig {
	return ShortenerConfig{
		MaxLen:           100,
		TabLen:           4,
		ReformatTags:     true,
		IgnoreGenerated:  true,
		ChainSplitDots:   true,
		BaseFormatterCmd: "gofmt",
	}
}

// loadFixtures reads every input fixture (skipping __exp.go expected-output
// files) into a name->contents map.
func loadFixtures(tb testing.TB) map[string][]byte {
	tb.Helper()

	paths, err := filepath.Glob("_fixtures/*.go")
	if err != nil {
		tb.Fatal(err)
	}

	out := map[string][]byte{}
	for _, p := range paths {
		if strings.HasSuffix(p, "__exp.go") {
			continue
		}
		contents, err := os.ReadFile(p)
		if err != nil {
			tb.Fatal(err)
		}
		out[filepath.Base(p)] = contents
	}
	if len(out) == 0 {
		tb.Fatal("no fixtures found")
	}
	return out
}

// BenchmarkShortenFixtures runs each fixture as its own sub-benchmark so
// regressions can be attributed to a specific input shape (chains, struct
// tags, generics, ...). Run with -benchmem to track allocations.
func BenchmarkShortenFixtures(b *testing.B) {
	fixtures := loadFixtures(b)

	for name, contents := range fixtures {
		b.Run(name, func(b *testing.B) {
			s := NewShortener(benchConfig())
			b.SetBytes(int64(len(contents)))
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := s.Shorten(contents); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkShortenCorpus measures aggregate throughput across every fixture in
// one op, approximating a mixed real-world file set.
func BenchmarkShortenCorpus(b *testing.B) {
	fixtures := loadFixtures(b)

	var total int64
	for _, c := range fixtures {
		total += int64(len(c))
	}

	s := NewShortener(benchConfig())
	b.SetBytes(total)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for _, contents := range fixtures {
			if _, err := s.Shorten(contents); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// genLongLines builds a synthetic file whose lines all exceed MaxLen, forcing
// the shortener through multiple annotate/parse/print rounds. This stresses the
// round loop in Shorten (the part most sensitive to per-round allocation).
func genLongLines(funcs int) []byte {
	var sb strings.Builder
	sb.WriteString("package main\n\n")
	sb.WriteString("import \"fmt\"\n\n")
	for i := range funcs {
		fmt.Fprintf(&sb, "func f%d() {\n", i)
		fmt.Fprintf(&sb,
			"\tfmt.Printf(\"%%s %%s %%s %%s %%s %%s %%s %%s\", \"argument_one_%d\", \"argument_two_%d\", \"argument_three_%d\", \"argument_four_%d\", \"argument_five_%d\", \"argument_six_%d\", \"argument_seven_%d\", \"argument_eight_%d\")\n",
			i, i, i, i, i, i, i, i)
		sb.WriteString("}\n\n")
	}
	return []byte(sb.String())
}

// BenchmarkShortenLongLines exercises the multi-round shortening path, which
// re-parses and re-prints the whole file each round.
func BenchmarkShortenLongLines(b *testing.B) {
	for _, funcs := range []int{10, 100} {
		contents := genLongLines(funcs)
		b.Run(fmt.Sprintf("funcs=%d", funcs), func(b *testing.B) {
			s := NewShortener(benchConfig())
			b.SetBytes(int64(len(contents)))
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if _, err := s.Shorten(contents); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
