package mempool

// Comparator decides the relative priority of two transactions.
// Returning true means a should be popped from the heap before b
// (i.e., a has higher priority).
//
// Implementations are free to use any combination of fee, nonce,
// arrival time, or other fields. The interface exists so callers can
// inject different ordering strategies without touching the heap or
// pool internals.
type Comparator interface {
	Higher(a, b *Transaction) bool
}

// FeeNonceComparator is the default production strategy:
//
//  1. Higher fee wins — maximises validator revenue
//  2. Tie-break on nonce ascending — enforces per-sender ordering, which
//     prevents a high-fee replacement tx from landing before its predecessor.
//  3. Secondary tie-break on arrival time (FIFO) — fair ordering when two
//     independent senders offer identical fees with the same nonce delta.
//
// This matches the behaviour of most modern EVM chains
type FeeNonceComparator struct{}

func (FeeNonceComparator) Higher(a, b *Transaction) bool {
	if a.Fee != b.Fee {
		return a.Fee > b.Fee
	}
	if a.Nonce != b.Nonce {
		return a.Nonce < b.Nonce // lower nonce executes first
	}
	return a.ArrivedAt.Before(b.ArrivedAt)
}

// TimestampComparator is a simpler FIFO strategy useful for testing.
type TimestampComparator struct{}

func (TimestampComparator) Higher(a, b *Transaction) bool {
	return a.ArrivedAt.Before(b.ArrivedAt)
}
