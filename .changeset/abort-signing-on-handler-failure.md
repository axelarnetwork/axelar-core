---
'@axelar-network/axelar-core': patch
---

Call the module's HandleFailed whenever a signing session cannot be completed, including when HandleCompleted errors or panics, so modules relying on a completed-or-failed callback are always notified.
