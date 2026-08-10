package coordinator

import (
	"reflect"
	"testing"
)

func TestRemovedGoTestEntrypointsReportsOnlyLostEntrypoints(t *testing.T) {
	before := `package sample
func TestKept(t *testing.T) {}
func TestLost(t *testing.T) {}
func BenchmarkLost(b *testing.B) {}
func helper() {}
`
	after := `package sample
func TestKept(t *testing.T) {}
func helper() {}
`
	want := []string{"BenchmarkLost", "TestLost"}
	if got := removedGoTestEntrypoints(before, after); !reflect.DeepEqual(got, want) {
		t.Fatalf("removed entrypoints = %v, want %v", got, want)
	}
}

func TestRemovedGoTestEntrypointsDoesNotCompeteWithSyntaxValidation(t *testing.T) {
	if got := removedGoTestEntrypoints(
		"package sample\nfunc TestOld(t *testing.T) {}\n",
		"package sample\nfunc TestOld(",
	); got != nil {
		t.Fatalf("malformed proposal reported removals %v, want syntax validation to decide", got)
	}
}
