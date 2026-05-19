# Implementation of a simple transaction mempool

This repo implements a toy mempool implementation with two key interfaces:

* A `Comparator` that allows for different pluggable implementations for transaction ordering in the pool.
* A `BlockTrigger` that determines when new blocks should be produced in the miner.

## Quick start

```bash
# Run all tests (add -race to catch data races)
go test ./... -race -v

# Run the interactive simulation (default: composite trigger)
go run ./cmd/mempool

# Timer trigger only: produce a block every 2 s
go run ./cmd/mempool -trigger timer -interval 2s

# Threshold trigger only: produce a block when 5 txs are pending
go run ./cmd/mempool -trigger threshold -threshold 5

# Composite trigger (OR): whichever fires first
go run ./cmd/mempool -trigger composite -interval 3s -threshold 8

# Custom simulation: 30 txs, 3-tx block cap, composite trigger
go run ./cmd/mempool -txs 30 -max-txs 3 -trigger composite -interval 2s -threshold 8
```

### Flags

| Flag | Default | Description |
|---|---|---|
| `-txs` | `20` | Number of random transactions to simulate |
| `-block-gas` | `210000` | Gas limit per block |
| `-max-txs` | `5` | Max transactions per block |
| `-trigger` | `composite` | Trigger mode: `timer`, `threshold`, or `composite` |
| `-threshold` | `10` | Threshold trigger: fire when pool reaches N txs |
| `-interval` | `5s` | Timer trigger interval |
| `-seed` | `42` | Random seed for reproducible runs |
