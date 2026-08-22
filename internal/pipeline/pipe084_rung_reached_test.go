package pipeline

import "testing"

func TestPIPE084_RungAtLeastOrdersByModelThenEffort(t *testing.T) {
	ladder := DefaultLadder()
	cases := []struct {
		name      string
		candidate string
		finished  string
		want      bool
	}{
		{"same rung reaches itself", ladder[0], ladder[0], true},
		{"finishing above the candidate reaches it", ladder[0], ladder[3], true},
		{"finishing below the candidate does not reach it", ladder[2], ladder[0], false},
		{"finishing on the exact top rung reaches the top rung", ladder[3], ladder[3], true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := RungAtLeast(testCase.candidate, testCase.finished)
			if err != nil {
				t.Fatal(err)
			}
			if got != testCase.want {
				t.Errorf("RungAtLeast(%q, %q) = %v, want %v",
					testCase.candidate, testCase.finished, got, testCase.want)
			}
		})
	}
}

func TestPIPE084_RungAtLeastRejectsAMalformedRung(t *testing.T) {
	if _, err := RungAtLeast("not-a-rung", DefaultLadder()[0]); err == nil {
		t.Error("RungAtLeast with a malformed candidate = nil error, want an error")
	}
	if _, err := RungAtLeast(DefaultLadder()[0], "not-a-rung"); err == nil {
		t.Error("RungAtLeast with a malformed finished rung = nil error, want an error")
	}
}
