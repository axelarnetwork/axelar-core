---
'@axelar-network/axelar-core': patch
---

[State Machine Breaking] Bump wasmd to v0.60.11-rc.4 and wasmvm to v2.3.7-rc.4 for a CosmWasm security fix. Dynamically linked binaries need the patched libwasmvm v2.3.7-rc.4.so; nodes with an older libwasmvm refuse to start.
