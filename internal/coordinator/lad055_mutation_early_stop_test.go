package coordinator

import "testing"

func TestLAD055_MutationPassStopsOnlyAtTheConclusiveBoundary(t *testing.T) {
	for _, test := range []struct {
		name      string
		caught    int
		planned   int
		threshold float64
		want      bool
	}{
		{"half of twelve", 6, 12, 50, true},
		{"one below half", 5, 12, 50, false},
		{"all of one", 1, 1, 50, true},
		{"nothing caught", 0, 12, 50, false},
		{"no plan", 1, 0, 50, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := mutationPassIsConclusive(
				test.caught, test.planned, test.threshold); got != test.want {
				t.Fatalf("conclusive = %t, want %t", got, test.want)
			}
		})
	}
}
