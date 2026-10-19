---
'@axelar-network/axelar-core': minor
---

Bound each EVM command batch by encoded size as well as gas, so a batch can't encode past the destination chain's per-transaction size limit. The bound is a per-chain governance parameter (commandBatchSizeLimit), defaulted for the go-ethereum family and tightenable for chains with a smaller limit; a migration seeds it for every existing EVM chain
