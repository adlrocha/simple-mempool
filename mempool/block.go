package mempool

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"
)

// BlockHeader struct with the basic info for a block.
type BlockHeader struct {
	Height    uint64
	PrevHash  string
	Timestamp time.Time
	TxCount   int // we could make this a transaction hash similar to the transaction root if needed. Leaving count for simplicity
	GasUsed   uint64
	GasLimit  uint64
}

// Block pairs a header with its ordered transaction set.
type Block struct {
	Header BlockHeader
	Txs    []*Transaction
	Hash   string
}

// newBlock assembles a block from a header template and a set of transactions,
// then computes its hash.
func newBlock(header BlockHeader, txs []*Transaction) *Block {
	header.TxCount = len(txs)
	var gasUsed uint64
	for _, tx := range txs {
		gasUsed += tx.GasLimit
	}
	header.GasUsed = gasUsed

	b := &Block{Header: header, Txs: txs}
	b.Hash = b.computeHash()
	return b
}

func (b *Block) computeHash() string {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s:%d:%d",
		b.Header.Height,
		b.Header.PrevHash,
		b.Header.Timestamp.UnixNano(),
		b.Header.GasUsed,
	)
	for _, tx := range b.Txs {
		fmt.Fprintf(h, ":%s", tx.Hash())
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (b *Block) String() string {
	return fmt.Sprintf("Block{height=%d hash=%s... prevHash=%s... txs=%d gasUsed=%d}",
		b.Header.Height,
		b.Hash[:8],
		func() string {
			if len(b.Header.PrevHash) >= 8 {
				return b.Header.PrevHash[:8]
			}
			return b.Header.PrevHash
		}(),
		b.Header.TxCount,
		b.Header.GasUsed,
	)
}
