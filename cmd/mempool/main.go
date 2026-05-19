// Command mempool is a runnable simulation of the transaction pool.
//
// Usage:
//
//	go run ./cmd/mempool [flags]
//
// Flags:
//
//	-txs       number of random transactions to generate (default 20)
//	-block-gas gas limit per block (default 210000)
//	-max-txs   max transactions per block (default 5)
//	-trigger   trigger mode: timer | threshold | composite (default composite)
//	-threshold trigger block production at this tx count (default 10)
//	-interval  also trigger on this timer interval, e.g. "3s" (default 5s)
//	-seed      random seed for reproducible runs (default 42)
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/adlrocha/simple-mempool/mempool"
)

func main() {
	txCount := flag.Int("txs", 20, "number of transactions to simulate")
	blockGas := flag.Uint64("block-gas", 210_000, "gas limit per block")
	maxTxs := flag.Int("max-txs", 5, "max transactions per block")
	triggerMode := flag.String("trigger", "composite", "trigger mode: timer | threshold | composite")
	threshold := flag.Int("threshold", 10, "threshold trigger: fire when pool reaches N txs")
	interval := flag.Duration("interval", 5*time.Second, "timer trigger interval")
	seed := flag.Uint64("seed", 42, "random seed")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	rng := rand.New(rand.NewPCG(*seed, *seed^0xdeadbeef))

	cfg := mempool.Config{
		MaxSize:        10_000,
		BlockGasLimit:  *blockGas,
		MaxTxsPerBlock: *maxTxs,
	}

	pool := mempool.New(cfg, mempool.FeeNonceComparator{})
	chain := mempool.NewChain()

	var trigger mempool.BlockTrigger
	switch *triggerMode {
	case "timer":
		trigger = mempool.NewTimerTrigger(*interval)
		slog.Info("trigger: timer", "interval", *interval)
	case "threshold":
		trigger = mempool.NewThresholdTrigger(*threshold)
		slog.Info("trigger: threshold", "n", *threshold)
	case "composite":
		trigger = mempool.NewCompositeTrigger(
			mempool.NewTimerTrigger(*interval),
			mempool.NewThresholdTrigger(*threshold),
		)
		slog.Info("trigger: composite (timer OR threshold)", "interval", *interval, "threshold", *threshold)
	default:
		fmt.Fprintf(os.Stderr, "unknown trigger mode %q — must be timer, threshold, or composite\n", *triggerMode)
		os.Exit(1)
	}

	// Convenient callback to print the block that was created
	blockPrintCb := func(b *mempool.Block) {
		fmt.Printf("\n╔══ Block sealed ══════════════════════════════════════════\n")
		fmt.Printf("║  height   : %d\n", b.Header.Height)
		fmt.Printf("║  hash     : %s\n", b.Hash)
		fmt.Printf("║  prevHash : %s\n", b.Header.PrevHash)
		fmt.Printf("║  time     : %s\n", b.Header.Timestamp.Format(time.RFC3339))
		fmt.Printf("║  txCount  : %d\n", b.Header.TxCount)
		fmt.Printf("║  gasUsed  : %d / %d\n", b.Header.GasUsed, b.Header.GasLimit)
		fmt.Printf("╠══ Transactions (highest priority first) ════════════════\n")
		for i, tx := range b.Txs {
			fmt.Printf("║  [%2d] %s…  sender=%-10s  nonce=%d  fee=%d  gas=%d\n",
				i+1, tx.Hash()[:12], tx.Sender, tx.Nonce, tx.Fee, tx.GasLimit)
		}
		fmt.Printf("╚═════════════════════════════════════════════════════════\n\n")
	}

	miner := mempool.NewMiner(pool, chain, trigger, blockPrintCb)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	miner.Start(ctx)

	senders := []string{"alice", "bob", "carol", "dave", "eve"}
	senderNonces := make(map[string]uint64)

	fmt.Printf("Inserting %d transactions…\n\n", *txCount)

	for i := range *txCount {
		sender := senders[rng.IntN(len(senders))]
		nonce := senderNonces[sender]
		senderNonces[sender]++

		fee := uint64(rng.IntN(500) + 1)
		gas := uint64(21_000)
		if rng.IntN(10) == 0 {
			// Occasional heavy tx
			gas = uint64(rng.IntN(60_000) + 30_000)
		}

		t := &mempool.Transaction{
			Sender:    sender,
			Recipient: "contract",
			Nonce:     nonce,
			Fee:       fee,
			GasLimit:  gas,
			Payload:   []byte(fmt.Sprintf("data-%d", i)),
		}

		if err := miner.AddTx(t); err != nil {
			slog.Warn("rejected tx", "hash", t.Hash()[:12], "reason", err)
			senderNonces[sender]-- // undo the nonce advance for failed inserts
			continue
		}

		fmt.Printf("  + %s…  sender=%-6s  nonce=%d  fee=%3d  gas=%d\n",
			t.Hash()[:12], t.Sender, t.Nonce, t.Fee, t.GasLimit)

		// Spread insertions so the timer trigger also has a chance to fire.
		time.Sleep(time.Duration(rng.IntN(150)+50) * time.Millisecond)
	}

	// Let the miner drain any remaining transactions.
	fmt.Println("\nAll transactions inserted. Waiting for remaining blocks…")
	select {
	case <-ctx.Done():
	// wait for 10 seconds in case there are blocks to be sealed still.
	// We could use here a cleaner approach where we inspect the mempool to see if there are transactions
	// pending and synchronouosly stop.
	case <-time.After(10 * time.Second):
	}

	stop()
	miner.Stop()

	blocks := chain.Blocks()
	fmt.Printf("\n══ Chain summary: %d blocks sealed ══════════════════════\n", len(blocks))
	for _, b := range blocks {
		fmt.Printf("  height=%d  txs=%d  gas=%d/%d  hash=%s…\n",
			b.Header.Height, b.Header.TxCount, b.Header.GasUsed, b.Header.GasLimit, b.Hash[:12])
	}
	remaining := pool.Len()
	if remaining > 0 {
		fmt.Printf("\n  %d transactions remain in the pool (gas/count cap).\n", remaining)
	}
}
