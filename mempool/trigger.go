package mempool

import "time"

// BlockTrigger decides when the miner/sequencer should attempt to seal a new
// block. Implementations receive the pool-state and return true when
// block production should fire.
//
// The interface is intentionally narrow so it is easy to compose, mock in
// tests, and swap out without touching the Miner.
type BlockTrigger interface {
	// ShouldProduce is called after every transaction insertion. pending is the
	// current number of transactions in the pool.
	ShouldProduce(pending int) bool

	// Reset is called after a block is successfully produced so the trigger can
	// clear any accumulated state (e.g. reset a timer or counter).
	Reset()
}

// TimerTrigger fires once per interval. It tracks elapsed time since the
// last reset independently of how often ShouldProduce is polled.
type TimerTrigger struct {
	interval time.Duration
	last     time.Time
	now      func() time.Time // injectable for tests
}

func NewTimerTrigger(interval time.Duration) *TimerTrigger {
	return &TimerTrigger{
		interval: interval,
		last:     time.Now(),
		now:      time.Now,
	}
}

func (t *TimerTrigger) ShouldProduce(_ int) bool {
	return t.now().Sub(t.last) >= t.interval
}

func (t *TimerTrigger) Reset() {
	t.last = t.now()
}

// ThresholdTrigger fires once the pool reaches or exceeds a target count.
// Useful for high-throughput chains that want full blocks rather than
// periodic half-empty ones.
type ThresholdTrigger struct {
	threshold int
}

func NewThresholdTrigger(n int) *ThresholdTrigger {
	return &ThresholdTrigger{threshold: n}
}

func (t *ThresholdTrigger) ShouldProduce(pending int) bool {
	return pending >= t.threshold
}

func (t *ThresholdTrigger) Reset() {} // stateless

// CompositeTrigger fires when ANY of its children fires (OR semantics).
// This lets us express logic like "produce a block every 5 seconds OR when 100
// transactions are pending" with pure composition.
type CompositeTrigger struct {
	children []BlockTrigger
}

// NewCompositeTrigger returns a trigger that fires when any child fires.
func NewCompositeTrigger(children ...BlockTrigger) *CompositeTrigger {
	return &CompositeTrigger{children: children}
}

func (c *CompositeTrigger) ShouldProduce(pending int) bool {
	for _, ch := range c.children {
		if ch.ShouldProduce(pending) {
			return true
		}
	}
	return false
}

func (c *CompositeTrigger) Reset() {
	for _, ch := range c.children {
		ch.Reset()
	}
}
