---
'@axelar-network/axelar-core': patch
---

Reject transactions whose `TxRaw` encoding repeats `body_bytes` or `auth_info_bytes`, which lets a signed transaction be re-encoded under a different hash and byte length
