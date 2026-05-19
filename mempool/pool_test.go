package mempool

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// Helpers

func cfg(maxSize, maxTxs int, gasLimit uint64) Config {
	return Config{MaxSize: maxSize, MaxTxsPerBlock: maxTxs, BlockGasLimit: gasLimit}
}

func makeTx(sender string, nonce, fee, gas uint64) *Transaction {
	return &Transaction{
		Sender:    sender,
		Recipient: "recv",
		Nonce:     nonce,
		Fee:       fee,
		GasLimit:  gas,
		ArrivedAt: time.Now(),
	}
}

func mustAdd(t *testing.T, p *Pool, txs ...*Transaction) {
	t.Helper()
	for _, tx := range txs {
		if err := p.Add(tx); err != nil {
			t.Fatalf("Add(%s): %v", tx.Hash(), err)
		}
	}
}

func txHashes(txs []*Transaction) []string {
	out := make([]string, len(txs))
	for i, tx := range txs {
		out[i] = tx.Hash()[:8]
	}
	return out
}

// Tests
func TestAdd_Basic(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	mustAdd(t, p, makeTx("alice", 0, 100, 21_000))
	if p.Len() != 1 {
		t.Fatalf("expected 1, got %d", p.Len())
	}
}

func TestAdd_DuplicateID(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	tx := makeTx("alice", 0, 100, 21_000)
	mustAdd(t, p, tx)
	// Adding the exact same tx again must be rejected.
	err := p.Add(tx)
	if err != ErrDuplicateTx {
		t.Fatalf("expected ErrDuplicateTx, got %v", err)
	}
}

func TestAdd_ZeroGas(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	err := p.Add(makeTx("alice", 0, 100, 0))
	if err != ErrInvalidGas {
		t.Fatalf("expected ErrInvalidGas, got %v", err)
	}
}

func TestAdd_GasExceedsBlockLimit(t *testing.T) {
	p := New(cfg(100, 50, 1_000), FeeNonceComparator{})
	err := p.Add(makeTx("alice", 0, 100, 2_000))
	if err != ErrInvalidGas {
		t.Fatalf("expected ErrInvalidGas, got %v", err)
	}
}

func TestAdd_NonceTooLow(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	mustAdd(t, p, makeTx("alice", 0, 100, 21_000))
	err := p.Add(makeTx("alice", 0, 100, 42_000))
	if err != ErrNonceTooLow {
		t.Fatalf("expected ErrNonceTooLow, got %v", err)
	}
}

func TestAdd_PoolFull(t *testing.T) {
	p := New(cfg(2, 50, 1_000_000), FeeNonceComparator{})
	mustAdd(t, p,
		makeTx("alice", 0, 100, 21_000),
		makeTx("alice", 1, 200, 21_000),
	)
	err := p.Add(makeTx("alice", 2, 300, 21_000))
	if err == nil {
		t.Fatal("expected pool-full error")
	}
}

func TestRemove(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	tx := makeTx("alice", 0, 100, 21_000)
	mustAdd(t, p, tx)
	if err := p.Remove(tx.Hash()); err != nil {
		t.Fatal(err)
	}
	if p.Len() != 0 {
		t.Fatal("expected empty pool after remove")
	}
}

func TestRemove_NotFound(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	if err := p.Remove("deadbeef"); err != ErrTxNotFound {
		t.Fatalf("expected ErrTxNotFound, got %v", err)
	}
}

func TestGet(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	tx := makeTx("alice", 0, 100, 21_000)
	mustAdd(t, p, tx)
	got, ok := p.Get(tx.Hash())
	if !ok || got.Sender != "alice" {
		t.Fatal("Get returned wrong tx")
	}
	_, ok = p.Get("missing")
	if ok {
		t.Fatal("Get should return false for unknown hash")
	}
}

// Priority ordering logic

func TestPendingOrder_ByFee(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	mustAdd(t, p,
		makeTx("alice", 0, 10, 21_000),
		makeTx("bob", 0, 50, 21_000),
		makeTx("carol", 0, 100, 21_000),
	)

	pending := p.Pending()
	if pending[0].Fee != 100 || pending[1].Fee != 50 || pending[2].Fee != 10 {
		t.Errorf("wrong fee order: %v", txHashes(pending))
	}
}

func TestPendingOrder_NonceTiebreak(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	// Nonces must be inserted in ascending order for the same sender.
	mustAdd(t, p,
		makeTx("alice", 0, 100, 21_000),
		makeTx("alice", 1, 100, 21_000),
		makeTx("alice", 2, 100, 21_000),
	)

	pending := p.Pending()
	for i, want := range []uint64{0, 1, 2} {
		if pending[i].Nonce != want {
			t.Errorf("position %d: want nonce %d got %d", i, want, pending[i].Nonce)
		}
	}
}

func TestPendingOrder_TimestampTiebreak(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	base := time.Now()

	early := makeTx("alice", 0, 100, 21_000)
	early.ArrivedAt = base

	late := makeTx("bob", 0, 100, 21_000)
	late.ArrivedAt = base.Add(time.Millisecond)

	mustAdd(t, p, late, early)
	pending := p.Pending()
	if pending[0].Sender != "alice" {
		t.Errorf("expected alice (early) first, got sender=%s", pending[0].Sender)
	}
}

// UpdateFee

func TestUpdateFee(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	cheap := makeTx("alice", 0, 10, 21_000)
	mustAdd(t, p,
		cheap,
		makeTx("bob", 0, 50, 21_000),
	)
	if err := p.UpdateFee(cheap.Hash(), 100); err != nil {
		t.Fatal(err)
	}
	pending := p.Pending()
	if pending[0].Fee != 100 || pending[0].Sender != "alice" {
		t.Errorf("expected alice first after fee bump, got sender=%s fee=%d", pending[0].Sender, pending[0].Fee)
	}
}

func TestUpdateFee_NotFound(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	if err := p.UpdateFee("deadbeef", 999); err != ErrTxNotFound {
		t.Fatalf("expected ErrTxNotFound, got %v", err)
	}
}

// SelectForBlock

func TestSelectForBlock_Priority(t *testing.T) {
	p := New(cfg(100, 3, 1_000_000), FeeNonceComparator{})
	mustAdd(t, p,
		makeTx("alice", 0, 10, 21_000),
		makeTx("bob", 0, 50, 21_000),
		makeTx("carol", 0, 100, 21_000),
		makeTx("dave", 0, 5, 21_000),
	)
	selected := p.SelectForBlock()
	if len(selected) != 3 {
		t.Fatalf("expected 3 selected, got %d", len(selected))
	}
	if selected[0].Fee != 100 || selected[1].Fee != 50 || selected[2].Fee != 10 {
		t.Errorf("unexpected fee order: %v %v %v", selected[0].Fee, selected[1].Fee, selected[2].Fee)
	}
	if p.Len() != 1 {
		t.Errorf("expected 1 remaining, got %d", p.Len())
	}
}

func TestSelectForBlock_GasLimit(t *testing.T) {
	// 50_000 gas limit; each tx is 21_000 — only 2 fit.
	p := New(cfg(100, 100, 50_000), FeeNonceComparator{})
	mustAdd(t, p,
		makeTx("alice", 0, 100, 21_000),
		makeTx("bob", 0, 90, 21_000),
		makeTx("carol", 0, 80, 21_000),
	)
	selected := p.SelectForBlock()
	if len(selected) != 2 {
		t.Fatalf("expected 2 (gas cap), got %d", len(selected))
	}
}

func TestSelectForBlock_EmptyPool(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	if len(p.SelectForBlock()) != 0 {
		t.Fatal("expected empty selection from empty pool")
	}
}

func TestSelectForBlock_RemovesSelected(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	mustAdd(t, p, makeTx("alice", 0, 100, 21_000))
	p.SelectForBlock()
	if p.Len() != 0 {
		t.Fatal("selected tx must be removed from pool")
	}
}

// Chain and Block

func TestChainAppend(t *testing.T) {
	c := NewChain()
	if c.Head() != genesisHash {
		t.Fatal("initial tip should be genesis hash")
	}
	txs := []*Transaction{makeTx("alice", 0, 100, 21_000)}
	b := c.Append(txs, 1_000_000)

	if b.Header.Height != 1 {
		t.Errorf("expected height 1, got %d", b.Header.Height)
	}
	if b.Header.PrevHash != genesisHash {
		t.Error("first block must reference genesis hash")
	}
	if c.Head() != b.Hash {
		t.Error("chain tip must advance to new block hash")
	}
	if c.Height() != 1 {
		t.Errorf("expected chain height 1, got %d", c.Height())
	}
}

func TestChainLinked(t *testing.T) {
	c := NewChain()
	b0 := c.Append([]*Transaction{makeTx("alice", 0, 100, 21_000)}, 1_000_000)
	b1 := c.Append([]*Transaction{makeTx("bob", 0, 100, 21_000)}, 1_000_000)
	if b1.Header.PrevHash != b0.Hash {
		t.Error("consecutive blocks must be linked via prevHash")
	}
}

func TestBlockHash_Deterministic(t *testing.T) {
	txs := []*Transaction{makeTx("alice", 0, 100, 21_000)}
	hdr := BlockHeader{Height: 0, PrevHash: genesisHash, Timestamp: time.Unix(0, 0)}
	if newBlock(hdr, txs).Hash != newBlock(hdr, txs).Hash {
		t.Error("block hash must be deterministic")
	}
}

// Triggerse

func TestTimerTrigger(t *testing.T) {
	now := time.Now()
	tr := &TimerTrigger{interval: time.Second, last: now, now: func() time.Time { return now }}
	if tr.ShouldProduce(0) {
		t.Fatal("should not fire at t=0")
	}
	tr.now = func() time.Time { return now.Add(time.Second) }
	if !tr.ShouldProduce(0) {
		t.Fatal("should fire after interval elapsed")
	}
	tr.Reset()
	if tr.ShouldProduce(0) {
		t.Fatal("should not fire immediately after reset")
	}
}

func TestThresholdTrigger(t *testing.T) {
	tr := NewThresholdTrigger(5)
	if tr.ShouldProduce(4) {
		t.Fatal("should not fire below threshold")
	}
	if !tr.ShouldProduce(5) {
		t.Fatal("should fire at threshold")
	}
}

func TestCompositeTrigger_OR(t *testing.T) {
	now := time.Now()
	timer := &TimerTrigger{interval: time.Hour, last: now, now: func() time.Time { return now }}
	threshold := NewThresholdTrigger(10)
	comp := NewCompositeTrigger(timer, threshold)

	if comp.ShouldProduce(5) {
		t.Fatal("neither child should fire")
	}
	if !comp.ShouldProduce(10) {
		t.Fatal("threshold child should fire composite")
	}
}

// Comparators

func TestTimestampComparator(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), TimestampComparator{})
	base := time.Now()

	first := makeTx("alice", 0, 10, 21_000)
	first.ArrivedAt = base

	second := makeTx("bob", 0, 9999, 21_000)
	second.ArrivedAt = base.Add(time.Millisecond)

	mustAdd(t, p, first, second)
	pending := p.Pending()
	if pending[0].Sender != "alice" {
		t.Errorf("timestamp comparator: expected alice first, got sender=%s", pending[0].Sender)
	}
}

// Concurrency

func TestConcurrentAdd(t *testing.T) {
	p := New(cfg(10_000, 500, 10_000_000), FeeNonceComparator{})
	var wg sync.WaitGroup
	const goroutines = 50
	const txsEach = 20

	for g := range goroutines {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for n := range txsEach {
				_ = p.Add(makeTx(
					fmt.Sprintf("sender%d", g),
					uint64(n),
					uint64(n*10),
					21_000,
				))
			}
		}(g)
	}
	wg.Wait()
	if p.Len() > goroutines*txsEach {
		t.Errorf("pool has more txs than inserted: %d", p.Len())
	}
}

func TestConcurrentSelectAndAdd(t *testing.T) {
	p := New(cfg(10_000, 50, 10_000_000), FeeNonceComparator{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 200 {
			_ = p.Add(makeTx(fmt.Sprintf("s%d", i), 0, uint64(i), 21_000))
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 20 {
			p.SelectForBlock()
			time.Sleep(time.Millisecond)
		}
	}()

	wg.Wait()
}

// NextNonce

func TestNextNonce(t *testing.T) {
	p := New(cfg(100, 50, 1_000_000), FeeNonceComparator{})
	if p.NextNonce("alice") != 0 {
		t.Fatal("unknown sender should return nonce 0")
	}
	mustAdd(t, p, makeTx("alice", 0, 100, 21_000))
	if p.NextNonce("alice") != 1 {
		t.Fatalf("expected 1, got %d", p.NextNonce("alice"))
	}
	mustAdd(t, p, makeTx("alice", 1, 100, 21_000))
	if p.NextNonce("alice") != 2 {
		t.Fatalf("expected 2, got %d", p.NextNonce("alice"))
	}
}
