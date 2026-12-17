---
'@axelar-network/axelar-core': patch
---

Keep vald running when an EVM chain's RPC endpoint is unreachable at startup: log the failure and retry the connection whenever that chain's RPC is needed, instead of panicking and taking down every other chain with it.
