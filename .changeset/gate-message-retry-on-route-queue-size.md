---
'@axelar-network/axelar-core': minor
---

Reject `RetryFailedMessage` while more than 30 messages are still waiting to be routed, and `RetryFailedEvent` while more than 30 events are still waiting to be processed on that chain, so retries can't compete with regular traffic when the chain is busy.
