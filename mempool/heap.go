package mempool

import "container/heap"

// txHeap is an internal min/max heap whose ordering is delegated entirely to
// a Comparator implementation that determines how to perform the transaction
// ordering in theheap. This allows us to implement any kind of ordering we may want
// in the heap.
//
// The slice stores *heapItem rather than *Transaction so that we can track
// each element's current slice index. That index is required by heap.Fix and
// heap.Remove, which let us update or evict an arbitrary element in O(log n)
// without a full rebuild.
type txHeap struct {
	items []*heapItem
	cmp   Comparator
}

type heapItem struct {
	tx    *Transaction
	index int // position in items slice; kept current by Swap
}

// We implement the Heap interface over txHeap to support heap operations
// over items without having to reimplement it.
func (h *txHeap) Len() int { return len(h.items) }

func (h *txHeap) Less(i, j int) bool {
	return h.cmp.Higher(h.items[i].tx, h.items[j].tx)
}

func (h *txHeap) Swap(i, j int) {
	h.items[i], h.items[j] = h.items[j], h.items[i]
	h.items[i].index = i
	h.items[j].index = j
}

func (h *txHeap) Push(x any) {
	item := x.(*heapItem)
	item.index = len(h.items)
	h.items = append(h.items, item)
}

func (h *txHeap) Pop() any {
	old := h.items
	n := len(old)
	item := old[n-1]
	old[n-1] = nil // avoid memory leak
	h.items = old[:n-1]
	item.index = -1 // this prevents potential issues with stale references so it clearly signals that's been popped.
	return item
}

func newTxHeap(cmp Comparator) *txHeap {
	return &txHeap{cmp: cmp}
}

func (h *txHeap) push(tx *Transaction) *heapItem {
	item := &heapItem{tx: tx}
	heap.Push(h, item)
	return item
}

func (h *txHeap) popTop() *Transaction {
	if h.Len() == 0 {
		return nil
	}
	return heap.Pop(h).(*heapItem).tx
}

func (h *txHeap) remove(item *heapItem) {
	heap.Remove(h, item.index)
}

// fixHeap is a thin wrapper around heap.Fix. This is needed if we want to
// make updates to transctions, in order to recover the order on the heap.
func fixHeap(h *txHeap, i int) {
	heap.Fix(h, i)
}

func (h *txHeap) peek() *Transaction {
	if h.Len() == 0 {
		return nil
	}
	return h.items[0].tx
}
