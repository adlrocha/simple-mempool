// Package mempool includes a simple implementation of a mempool
package mempool

import (
	"errors"
	"sync"
	"time"
)

var (
	// ErrDuplicateTx is returned when a transaction with the same hash already exists in the pool.
	ErrDuplicateTx = errors.New("transaction already in pool")

	// ErrTxNotFound is returned when an operation targets a transaction that is not in the pool.
	ErrTxNotFound = errors.New("transaction not found")

	// ErrInvalidGas is returned when a transaction's GasLimit is zero or exceeds the block gas cap.
	ErrInvalidGas = errors.New("invalid gas limit")

	// ErrNonceTooLow is returned when a transaction's nonce is below the expected next nonce for that sender.
	ErrNonceTooLow = errors.New("nonce too low")
)

// Config holds pool-wide limits. All fields are required; zero values mean
// no limit, which is only appropriate in unit tests.
type Config struct {
	// MaxSize is the maximum number of pending transactions. New arrivals are
	// dropped when the pool is full (eviction of cheaper txs is an improvement
	// noted in Pool.Add's documentation).
	MaxSize int

	// BlockGasLimit is the maximum cumulative gas a block may consume.
	BlockGasLimit uint64

	// MaxTxsPerBlock caps how many transactions fit in one block regardless of
	// remaining gas headroom. Analogous to Ethereum's block transaction limit.
	MaxTxsPerBlock int
}

// Pool is a thread-safe, priority-ordered pending transaction store.
//
// Internally it combines:
//   - a max-heap keyed by the injected Comparator (O(log n) insert/remove) to keep order
//   - a flat map for O(1) lookup and duplicate detection
//   - a per-sender nonce map for replay protection
type Pool struct {
	lk       sync.RWMutex
	cfg      Config
	heap     *txHeap
	index    map[string]*heapItem // txID -> heap item
	nonces   map[string]uint64    // sender -> next expected nonce
	senderTx map[string][]string  // sender -> ordered list of txIDs (for nonce queries)
}

// New creates a Pool with the given Config and Comparator.
func New(cfg Config, cmp Comparator) *Pool {
	if cmp == nil {
		cmp = FeeNonceComparator{}
	}
	return &Pool{
		cfg:      cfg,
		heap:     newTxHeap(cmp),
		index:    make(map[string]*heapItem),
		nonces:   make(map[string]uint64),
		senderTx: make(map[string][]string),
	}
}

// Add validates and inserts tx into the pool.
//
// Validation checks (in order):
//  1. Duplicate ID detection
//  2. GasLimit > 0 and ≤ BlockGasLimit (if BlockGasLimit > 0)
//  3. Nonce ≥ next expected nonce for sender (replay protection)
//  4. Pool capacity
//
// ArrivedAt is stamped here if the caller left it zero so that the
// Comparator always has a meaningful tie-break value.
func (p *Pool) Add(tx *Transaction) error {
	if tx.ArrivedAt.IsZero() {
		tx.ArrivedAt = time.Now()
	}

	p.lk.Lock()
	defer p.lk.Unlock()

	if _, exists := p.index[tx.Hash()]; exists {
		return ErrDuplicateTx
	}

	if tx.GasLimit == 0 || (p.cfg.BlockGasLimit > 0 && tx.GasLimit > p.cfg.BlockGasLimit) {
		return ErrInvalidGas
	}

	if expected, seen := p.nonces[tx.Sender]; seen && tx.Nonce < expected {
		return ErrNonceTooLow
	}

	if p.cfg.MaxSize > 0 && p.heap.Len() >= p.cfg.MaxSize {
		// A production implementation would evict the lowest-priority tx when
		// the new tx has higher priority. For this implementation we simply
		// reject to avoid silent data loss — the caller can retry after the
		// next block drains some space.
		return errors.New("pool is full")
	}

	item := p.heap.push(tx)
	p.index[tx.Hash()] = item
	p.senderTx[tx.Sender] = append(p.senderTx[tx.Sender], tx.Hash())

	// Advance the per-sender nonce cursor.
	if next := tx.Nonce + 1; next > p.nonces[tx.Sender] {
		p.nonces[tx.Sender] = next
	}

	return nil
}

// Remove evicts the transaction with the given ID.
func (p *Pool) Remove(txID string) error {
	p.lk.Lock()
	defer p.lk.Unlock()
	return p.remove(txID)
}

// remove is the internal (lock-held) removal path.
func (p *Pool) remove(txID string) error {
	item, ok := p.index[txID]
	if !ok {
		return ErrTxNotFound
	}
	p.heap.remove(item)
	delete(p.index, txID)
	p.pruneSenderList(item.tx.Sender, txID)
	return nil
}

func (p *Pool) pruneSenderList(sender, txID string) {
	list := p.senderTx[sender]
	for i, id := range list {
		if id == txID {
			p.senderTx[sender] = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(p.senderTx[sender]) == 0 {
		delete(p.senderTx, sender)
	}
}

// UpdateFee changes a pending transaction's fee and re-positions it in the
// heap.
func (p *Pool) UpdateFee(txID string, newFee uint64) error {
	p.lk.Lock()
	defer p.lk.Unlock()

	item, ok := p.index[txID]
	if !ok {
		return ErrTxNotFound
	}
	item.tx.Fee = newFee
	// heap.Fix restores the heap invariant after the in-place mutation, O(log n).
	fixHeap(p.heap, item.index)
	return nil
}

// Get returns the transaction with the given ID/hash without removing it.
func (p *Pool) Get(txID string) (*Transaction, bool) {
	p.lk.RLock()
	defer p.lk.RUnlock()
	item, ok := p.index[txID]
	if !ok {
		return nil, false
	}
	return item.tx, true
}

// Len returns the current number of pending transactions.
func (p *Pool) Len() int {
	p.lk.RLock()
	defer p.lk.RUnlock()
	return p.heap.Len()
}

// Pending returns a snapshot of all pending transactions ordered by priority.
// The returned slice is a copy; mutations do not affect the pool.
func (p *Pool) Pending() []*Transaction {
	p.lk.RLock()
	defer p.lk.RUnlock()

	out := make([]*Transaction, len(p.heap.items))
	for i, item := range p.heap.items {
		out[i] = item.tx
	}
	// The heap array is not fully sorted even if the heap is; drain a copy to get sorted order.
	// We must re-push into a fresh heap rather than copying the heapItem slice
	// directly: heapItem pointers are shared with p.index, and popTop sets
	// item.index = -1 on each popped item, which would corrupt the live pool's
	// index. Re-pushing allocates new heapItems owned solely by this temporary
	// heap, so draining it is safe.
	h := &txHeap{cmp: p.heap.cmp}
	for _, tx := range out {
		h.push(tx)
	}
	sorted := make([]*Transaction, 0, len(out))
	for h.Len() > 0 {
		sorted = append(sorted, h.popTop())
	}
	return sorted
}

// SelectForBlock pulls up to the block limits worth of transactions from the
// pool in priority order. Selected transactions are atomically removed.
//
// The returned slice is ready to be embedded in a Block. The caller owns it.
func (p *Pool) SelectForBlock() []*Transaction {
	p.lk.Lock()
	defer p.lk.Unlock()

	var (
		selected []*Transaction
		gasUsed  uint64
	)

	for p.heap.Len() > 0 {
		if p.cfg.MaxTxsPerBlock > 0 && len(selected) >= p.cfg.MaxTxsPerBlock {
			break
		}

		top := p.heap.peek()
		if p.cfg.BlockGasLimit > 0 && gasUsed+top.GasLimit > p.cfg.BlockGasLimit {
			// Skip this tx rather than stopping immediately — a smaller tx
			// further down in the heap might still fit. In practice clients lik clientsgo-ethereum
			// uses a similar "fill gaps" approach. For simplicity we stop here for simplicity, but this
			// is something that we could improve.
			break
		}

		tx := p.heap.popTop()
		delete(p.index, tx.Hash())
		p.pruneSenderList(tx.Sender, tx.Hash())
		gasUsed += tx.GasLimit
		selected = append(selected, tx)
	}

	return selected
}

// NextNonce returns the next expected nonce for a sender. Returns 0 if the
// sender has no history in this pool.
func (p *Pool) NextNonce(sender string) uint64 {
	p.lk.RLock()
	defer p.lk.RUnlock()
	return p.nonces[sender]
}
