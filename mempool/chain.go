package mempool

import (
	"sync"
	"time"
)

const genesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

// Chain maintains the canonical chai
type Chain struct {
	lk     sync.RWMutex
	blocks []*Block
	head   string
	height uint64
}

// NewChain initialises a chain with an implicit genesis block at height 0.
func NewChain() *Chain {
	return &Chain{head: genesisHash}
}

// Head of the chain
func (c *Chain) Head() string {
	c.lk.RLock()
	defer c.lk.RUnlock()
	return c.head
}

// Height of the chain
func (c *Chain) Height() uint64 {
	c.lk.RLock()
	defer c.lk.RUnlock()
	return c.height
}

// Append seals a new block. It stamps the header with the current chain tip
// and height, computes the block hash, appends it to the chain, and advances
// the tip.
func (c *Chain) Append(txs []*Transaction, gasLimit uint64) *Block {
	c.lk.Lock()
	defer c.lk.Unlock()

	// Increase the height
	c.height++
	header := BlockHeader{
		Height:    c.height,
		PrevHash:  c.head,
		Timestamp: time.Now(),
		GasLimit:  gasLimit,
	}

	b := newBlock(header, txs)
	c.blocks = append(c.blocks, b)
	c.head = b.Hash
	return b
}

// Blocks returns a copy of all the blocks of the chain
func (c *Chain) Blocks() []*Block {
	c.lk.RLock()
	defer c.lk.RUnlock()
	out := make([]*Block, len(c.blocks))
	copy(out, c.blocks)
	return out
}

// BlockAt returns the block at the given height, or nil if out of range.
func (c *Chain) BlockAt(height uint64) *Block {
	c.lk.RLock()
	defer c.lk.RUnlock()
	if height == 0 {
		return &Block{Hash: genesisHash} // we assume that the genesis block has an empty header.
	}
	if int(height) > len(c.blocks) {
		return nil
	}
	return c.blocks[height-1]
}
