---
'@axelar-network/axelar-core': minor
---

[State Machine Breaking] Return only the error codespace and code in batch and vote message responses. A batched message without a handler now fails with the same text as it would outside a batch. The full error text is kept in the `BatchedMessageFailed` event for batched messages and in the new `VoteHandlerFailed` event for failed vote handlers. Batch responses no longer include the events of successful batched messages; those remain in the transaction's events. Chains that ran the v1.6 upgrade keep the previous responses until they execute the `v1.6.2` upgrade.
