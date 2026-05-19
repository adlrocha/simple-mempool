// demo_test.go contains end-to-end tests for block generation and mempool logic. scenario-based test that mirrors the deliverable
package mempool_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/adlrocha/simple-mempool/mempool"
)

// TestDemo_FullScenario is the canonical integration test.
//
// Scenario:
//  1. Build a pool with a 5-tx threshold trigger.
//  2. Insert 8 transactions with deliberately varying fees and nonces.
//  3. After the first block is sealed, verify:
//     - block contains exactly the 5 highest-fee txs (respecting per-block cap)
//     - transactions are ordered by fee descending in the block
//     - the remaining 3 lower-fee txs are still in the pool
//     - blocks are properly linked via prevHash
func TestDemo_FullScenario(t *testing.T) {
	const blockTxCap = 5
	const blockGas = 210_000

	pool := mempool.New(mempool.Config{
		MaxSize:        1000,
		BlockGasLimit:  blockGas,
		MaxTxsPerBlock: blockTxCap,
	}, mempool.FeeNonceComparator{})

	chain := mempool.NewChain()
	trigger := mempool.NewThresholdTrigger(blockTxCap)

	var mu sync.Mutex
	var blocks []*mempool.Block
	miner := mempool.NewMiner(pool, chain, trigger, func(b *mempool.Block) {
		mu.Lock()
		blocks = append(blocks, b)
		mu.Unlock()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	miner.Start(ctx)

	// Eight transactions: fees 500, 400, 300, 200, 100, 50, 20, 10
	// Each from a distinct sender (no nonce dependency between them).
	fees := []uint64{100, 50, 500, 20, 200, 10, 300, 400}

	for i, fee := range fees {
		sender := fmt.Sprintf("sender-fee-%03d", fee)
		err := miner.AddTx(&mempool.Transaction{
			Sender:    sender,
			Recipient: "recv",
			Nonce:     0,
			Fee:       fee,
			GasLimit:  21_000,
		})
		if err != nil {
			t.Fatalf("AddTx[%d] fee=%d: %v", i, fee, err)
		}
	}

	// Wait for at least one block.
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(blocks)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	miner.Stop()

	mu.Lock()
	defer mu.Unlock()

	if len(blocks) == 0 {
		t.Fatal("no block was produced")
	}

	b := blocks[0]

	// Check block structure
	if b.Header.PrevHash == "" {
		t.Error("block must have a prevHash")
	}
	if b.Header.Timestamp.IsZero() {
		t.Error("block timestamp must be set")
	}
	if b.Hash == "" {
		t.Error("block hash must be set")
	}

	// Check tx count cap
	if b.Header.TxCount != blockTxCap {
		t.Errorf("expected %d txs in block, got %d", blockTxCap, b.Header.TxCount)
	}

	// Check the selection logic
	expectedTopFees := []uint64{500, 400, 300, 200, 100}
	for i, want := range expectedTopFees {
		got := b.Txs[i].Fee
		if got != want {
			t.Errorf("block tx[%d]: expected fee %d, got %d", i, want, got)
		}
	}

	// Check transactions removed from the mempool
	for _, tx := range b.Txs {
		if _, found := pool.Get(tx.Hash()); found {
			t.Errorf("tx %s was selected but is still in the pool", tx.Hash()[:8])
		}
	}

	// Check remaining transactions
	remaining := pool.Pending()
	if len(remaining) != 3 {
		t.Errorf("expected 3 remaining txs, got %d", len(remaining))
	}
	// They should be the 3 lowest-fee ones.
	remainingFees := []uint64{remaining[0].Fee, remaining[1].Fee, remaining[2].Fee}
	for _, f := range remainingFees {
		if f >= 100 {
			t.Errorf("remaining tx with fee %d should have been selected", f)
		}
	}

	// Inspect the chain
	if len(blocks) > 1 {
		for i := 1; i < len(blocks); i++ {
			if blocks[i].Header.PrevHash != blocks[i-1].Hash {
				t.Errorf("block %d not linked to block %d", i, i-1)
			}
		}
	}
}

// TestDemo_GasCapRespected verifies that block production respects the gas
// limit even when more transactions are pending.
func TestDemo_GasCapRespected(t *testing.T) {
	// 3 txs × 21_000 gas = 63_000 total. Cap at 50_000 → only 2 fit.
	pool := mempool.New(mempool.Config{
		MaxSize:        100,
		BlockGasLimit:  50_000,
		MaxTxsPerBlock: 100,
	}, mempool.FeeNonceComparator{})

	chain := mempool.NewChain()
	trigger := mempool.NewThresholdTrigger(3)

	var mu sync.Mutex
	var blocks []*mempool.Block
	miner := mempool.NewMiner(pool, chain, trigger, func(b *mempool.Block) {
		mu.Lock()
		blocks = append(blocks, b)
		mu.Unlock()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	miner.Start(ctx)

	for i, fee := range []uint64{300, 200, 100} {
		_ = miner.AddTx(&mempool.Transaction{
			Sender:    fmt.Sprintf("s%d", i),
			Recipient: "recv",
			Nonce:     0,
			Fee:       fee,
			GasLimit:  21_000,
		})
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(blocks)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	miner.Stop()

	mu.Lock()
	defer mu.Unlock()

	if len(blocks) == 0 {
		t.Fatal("no block produced")
	}
	b := blocks[0]
	if b.Header.GasUsed > 50_000 {
		t.Errorf("block gas %d exceeds limit 50_000", b.Header.GasUsed)
	}
	if b.Header.TxCount != 2 {
		t.Errorf("expected 2 txs (gas cap), got %d", b.Header.TxCount)
	}
}
