---
'@axelar-network/axelar-core': patch
---

Bump the cosmos-sdk fork to pick up the nested `Any` depth cap of 64 from cosmos/cosmos-sdk#26587, so the tx decoder rejects deeply nested messages before doing the work
