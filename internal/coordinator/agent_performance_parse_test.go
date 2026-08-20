package coordinator

import "testing"

// The benchmark parser must read a line from a benchmark that calls b.SetBytes.
//
// MEASURED ON RUNG 144. A benchmark that sets bytes makes Go print a throughput
// column between ns/op and B/op. The parser required B/op to follow ns/op
// immediately, so every such line failed to parse, the stage reported "no
// empirical samples were parsed; complexity remains unmeasured", and that
// verdict blocked non-functional, human-acceptance, and deliver -- leaving the
// task paused after 65 attempts with a program that compiled, tested green, and
// matched its acceptance example.
func TestBenchmarkParserReadsAThroughputColumn(t *testing.T) {
	withThroughput := "goos: windows\n" +
		"BenchmarkWrite/1-18  \t10000999\t         6.202 ns/op\t 161.24 MB/s\t       3 B/op\t       0 allocs/op\n" +
		"BenchmarkWrite/512-18         \t  816510\t        71.62 ns/op\t7148.91 MB/s\t    1315 B/op\t       0 allocs/op\n"
	samples := parsePerformanceBenchmarks(withThroughput, ".")
	if len(samples) != 2 {
		t.Fatalf("parsed %d samples from a SetBytes benchmark, want 2", len(samples))
	}
	if samples[0].Size != 1 || samples[1].Size != 512 {
		t.Fatalf("sizes = %d, %d; want 1 and 512", samples[0].Size, samples[1].Size)
	}
	if samples[0].Nanos != 6.202 {
		t.Fatalf("nanos = %v, want 6.202", samples[0].Nanos)
	}
	if samples[0].Bytes != 3 || samples[1].Bytes != 1315 {
		t.Fatalf("bytes = %v, %v; want 3 and 1315 -- the throughput column must "+
			"not be mistaken for B/op", samples[0].Bytes, samples[1].Bytes)
	}
}

// TestBenchmarkParserStillReadsALineWithoutThroughput: the column is optional,
// so the ordinary form must keep parsing.
func TestBenchmarkParserStillReadsALineWithoutThroughput(t *testing.T) {
	plain := "BenchmarkSum/64-8   \t 5867798\t        19.26 ns/op\t     182 B/op\t       0 allocs/op\n"
	samples := parsePerformanceBenchmarks(plain, ".")
	if len(samples) != 1 {
		t.Fatalf("parsed %d samples from an ordinary benchmark, want 1", len(samples))
	}
	if samples[0].Size != 64 || samples[0].Bytes != 182 {
		t.Fatalf("sample = %+v, want size 64 and 182 B/op", samples[0])
	}
}
