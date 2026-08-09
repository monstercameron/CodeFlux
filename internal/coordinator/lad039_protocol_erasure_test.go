package coordinator

import "testing"

func TestLAD039_HeapProtocolErasureIsNotAnAntiPattern(t *testing.T) {
	found := findingsFor(t, `package main

import "container/heap"

type item struct{ priority int }
type items []item

func (q items) Len() int           { return len(q) }
func (q items) Less(i, j int) bool { return q[i].priority < q[j].priority }
func (q items) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *items) Push(value any)    { *q = append(*q, value.(item)) }
func (q *items) Pop() any {
	old := *q
	last := old[len(old)-1]
	*q = old[:len(old)-1]
	return last
}

func next(q *items) item {
	return heap.Pop(q).(item)
}

func main() {}
`)
	if mentions(found, "parameter typed any") ||
		mentions(found, "type assertion") {
		t.Fatalf("protocol-required erasure was reported: %+v", found)
	}
}

func TestLAD039_ArbitraryErasureRemainsAnAntiPattern(t *testing.T) {
	found := findingsFor(t, `package main

func text(value any) string {
	result := value.(string)
	return result
}

func main() {}
`)
	if !mentions(found, "parameter typed any") {
		t.Errorf("an arbitrary any parameter was not reported: %+v", found)
	}
	if !mentions(found, "type assertion") {
		t.Errorf("an arbitrary assertion was not reported: %+v", found)
	}
}

func TestLAD039_IncompleteHeapLookalikeRemainsAnAntiPattern(t *testing.T) {
	found := findingsFor(t, `package main

import "container/heap"

type items []int

func (q *items) Push(value any) { *q = append(*q, value.(int)) }

func main() {
	var q items
	_ = heap.Interface(&q)
}
`)
	if !mentions(found, "parameter typed any") {
		t.Errorf("an incomplete protocol lookalike was exempted: %+v", found)
	}
}
