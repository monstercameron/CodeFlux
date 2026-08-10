package executor

import "testing"

func TestCanonicalGoSourceContentRemovesOnlyProvableTransportDecoration(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		changed bool
	}{
		{
			name:    "language tag",
			input:   "go\npackage main\n\nfunc main() {}\n",
			want:    "package main\n\nfunc main() {}\n",
			changed: true,
		},
		{
			name:    "markdown fence",
			input:   "```go\npackage main\n\nfunc main() {}\n```",
			want:    "package main\n\nfunc main() {}\n",
			changed: true,
		},
		{
			name:    "valid source untouched",
			input:   "package main\n\nfunc main() {}\n",
			want:    "package main\n\nfunc main() {}\n",
			changed: false,
		},
		{
			name:    "prose is not repaired",
			input:   "Here is the code:\npackage main\nfunc main() {}\n",
			want:    "Here is the code:\npackage main\nfunc main() {}\n",
			changed: false,
		},
		{
			name:    "invalid wrapped source remains invalid",
			input:   "```go\npackage main\nfunc main( {}\n```",
			want:    "```go\npackage main\nfunc main( {}\n```",
			changed: false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, changed := CanonicalGoSourceContent("main.go", test.input)
			if got != test.want || changed != test.changed {
				t.Fatalf("canonical = %q, %v; want %q, %v", got, changed, test.want, test.changed)
			}
		})
	}
}
