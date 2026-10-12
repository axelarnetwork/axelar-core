---
'@axelar-network/axelar-core': patch
---

Lower vald's default `max_batch_size` from 250 to 150, so that when vald merges pending broadcasts under load the resulting transaction stays well within the node's request size limits
