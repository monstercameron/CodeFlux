package coordinator

import (
	"testing"
	"time"
)

func TestAdaptiveMutationSuiteTimeoutUsesMeasuredBaseline(t *testing.T) {
	tests := []struct {
		name     string
		baseline time.Duration
		want     time.Duration
	}{
		{"tiny suite", 200 * time.Millisecond, 5 * time.Second},
		{"ordinary suite", 3 * time.Second, 14 * time.Second},
		{"large suite", 4 * time.Minute, 10 * time.Minute},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := adaptiveMutationSuiteTimeout(test.baseline); got != test.want {
				t.Fatalf("budget for %s = %s, want %s", test.baseline, got, test.want)
			}
		})
	}
}
