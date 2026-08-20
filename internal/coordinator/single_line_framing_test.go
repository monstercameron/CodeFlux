package coordinator

import "testing"

// The rung-151 case. The requirement says the program "prints one line per
// step" and names eleven steps; the model declared eleven outputs framed
// "first line" through "eleventh line". That is a more precise encoding than
// one output framed "one line per step" — it fixes their order too — and the
// check refused all of it, costing five of eight repair attempts.
func TestFramingDescribesASingleLine(t *testing.T) {
	cases := []struct {
		framing string
		single  bool
	}{
		// What the model actually wrote.
		{"first line", true},
		{"second line", true},
		{"eleventh line", true},
		// What the check used to demand.
		{"one line", true},
		{"one line per step", true},
		{"a single line", true},
		{"line", true},

		// Plural is the distinction this rule exists to draw.
		{"lines", false},
		{"three lines", false},
		// A singular claim stands even when a plural appears elsewhere: this
		// framing does say each output is one line. The plural guard exists to
		// reject a framing whose ONLY line-claim is plural, not any string that
		// happens to contain one.
		{"one line per step, eleven lines total", true},

		// "line" inside another word is not a framing.
		{"newline", false},
		{"multiline", false},
		{"inline value", false},
		{"newline-terminated", false},

		// No line claim at all.
		{"HTTP response status", false},
		{"one session cookie", false},
		{"stream", false},
		{"", false},
	}
	for _, testCase := range cases {
		if got := framingDescribesASingleLine(testCase.framing); got != testCase.single {
			t.Errorf("framingDescribesASingleLine(%q) = %t, want %t",
				testCase.framing, got, testCase.single)
		}
	}
}

// TestAPluralAfterASingularStillCounts. "one line, then the next line" names
// single lines twice; the plural guard must reject only an actual plural
// occurrence, not any string that happens to contain one elsewhere.
func TestAPluralAfterASingularStillCounts(t *testing.T) {
	if !framingDescribesASingleLine("one line followed by more lines") {
		t.Error("a singular occurrence was rejected because a plural appeared later")
	}
	if framingDescribesASingleLine("several lines of output") {
		t.Error("a framing with only a plural occurrence was accepted")
	}
}
