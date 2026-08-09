package coordinator

import (
	"testing"
	"time"
)

func TestLAD015_LiveLadderRefusesAShortOuterDeadline(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		present bool
		remain  time.Duration
		want    bool
	}{
		{name: "go default", present: true, remain: 10 * time.Minute},
		{name: "internal boundary", present: true, remain: 30 * time.Minute},
		{name: "explicit longer timeout", present: true,
			remain: 40 * time.Minute, want: true},
		{name: "explicit no timeout", want: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := ladderOuterDeadlineSufficient(
				testCase.present, testCase.remain); got != testCase.want {
				t.Fatalf("deadline decision = %t, want %t", got, testCase.want)
			}
		})
	}
}
