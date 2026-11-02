---
'@axelar-network/axelar-core': patch
---

Require the IBC path passed to `AddCosmosBasedChain` to name a channel on the `transfer` port that already exists and is open.
