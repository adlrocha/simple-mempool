package mempool

import (
	"context"
	"log/slog"
	"time"
)

// Miner ties a Pool to a Chain and drives periodic block production via a
// BlockTrigger. It runs a background goroutine that polls the trigger after
// each transaction insertion and on a fallback tick.
type Miner struct {
	pool     *Pool
	chain    *Chain
	trigger  BlockTrigger
	callback func(b *Block)
	logger   *slog.Logger

	notifyCh chan struct{}
	cancel   context.CancelFunc
	done     chan struct{}
}

// NewMiner creates a Miner. cb may be nil (blocks are still appended to chain).
func NewMiner(pool *Pool, chain *Chain, trigger BlockTrigger, cb func(b *Block)) *Miner {
	return &Miner{
		pool:     pool,
		chain:    chain,
		trigger:  trigger,
		callback: cb,
		logger:   slog.Default(),
		notifyCh: make(chan struct{}, 1),
		done:     make(chan struct{}),
	}
}

// Start launches the mining goroutine. It returns immediately; call Stop to
// shut down.
func (m *Miner) Start(ctx context.Context) {
	ctx, m.cancel = context.WithCancel(ctx)
	go func() {
		defer close(m.done)
		m.run(ctx)
	}()
}

// Stop cancels the mining goroutine and waits for it to exit.
func (m *Miner) Stop() {
	m.cancel()
	<-m.done
}

// notify wakes the miner to re-evaluate the trigger.
func (m *Miner) notify() {
	select {
	case m.notifyCh <- struct{}{}:
	default: // already a pending notification; skip
	}
}

// AddTx is a convenience wrapper that adds a transaction to the pool and then
// nptofoes the miner to re-evaluate the trigger. Use this instead of pool.Add
// directly when the Miner is running to notify about new transactions
func (m *Miner) AddTx(tx *Transaction) error {
	if err := m.pool.Add(tx); err != nil {
		return err
	}
	m.notify()
	return nil
}

// run is the background loop.
func (m *Miner) run(ctx context.Context) {
	// Fallback ticker ensures we check the timer-based trigger even when no
	// new transactions arrive.
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		// Move to should produce whenever we receive a notification in any of these channels
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-m.notifyCh:
		}

		if m.trigger.ShouldProduce(m.pool.Len()) {
			m.produce()
		}
	}
}

func (m *Miner) produce() {
	txs := m.pool.SelectForBlock()
	if len(txs) == 0 {
		// Don't seal an empty block; reset the trigger to recover the initial
		// state of the block trigger.
		m.trigger.Reset()
		return
	}

	b := m.chain.Append(txs, m.pool.cfg.BlockGasLimit)
	m.trigger.Reset()

	m.logger.Info("block sealed",
		"height", b.Header.Height,
		"txs", b.Header.TxCount,
		"gasUsed", b.Header.GasUsed,
		"hash", b.Hash[:8],
	)

	if m.callback != nil {
		m.callback(b)
	}
}
