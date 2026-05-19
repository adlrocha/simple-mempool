package mempool

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Transaction data structure
type Transaction struct {
	Sender    string
	Recipient string
	Nonce     uint64
	Fee       uint64 // in gas units × gas-price; higher = higher priority
	GasLimit  uint64 // max gas this tx may consume
	Payload   []byte
	ArrivedAt time.Time

	// idOnce guards lazy initialization of id.
	// sync.Once guarantees the closure passed to Do runs exactly once,
	// even if multiple goroutines call ID() simultaneously.
	idOnce sync.Once
	id     string
}

// ID returns the transaction's SHA-256 hash as a hex string.
// The hash is computed once on the first call and cached; every subsequent
// call (including concurrent ones) returns the cached value at the cost of
// a single atomic read.
// Note: I used this approach because the assignment specified the need for a unique ID,
// and it felt weird to have an arbitrary user-selected ID (which was my initial implementation).
func (tx *Transaction) ID() string {
	tx.idOnce.Do(func() {
		h := sha256.New()
		// Fee is intentionally excluded: UpdateFee mutates the fee in-place
		// after the ID is cached, so including it would make the cached hash
		// stale and break all subsequent index lookups.
		// Fixing it may require more logic in updateFee that I rather keeping out for now.
		fmt.Fprintf(h, "%s:%s:%d:%d:%x",
			tx.Sender, tx.Recipient,
			tx.Nonce, tx.GasLimit,
			tx.Payload,
		)
		tx.id = hex.EncodeToString(h.Sum(nil))
	})
	return tx.id
}

// Hash that determines the unique identity of the transaction.
func (tx *Transaction) Hash() string {
	return tx.ID()
}

func (tx *Transaction) String() string {
	return fmt.Sprintf("Tx{hash=%s... sender=%s nonce=%d fee=%d gas=%d}",
		tx.ID()[:8], tx.Sender, tx.Nonce, tx.Fee, tx.GasLimit)
}
