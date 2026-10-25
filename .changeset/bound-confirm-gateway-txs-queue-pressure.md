---
'@axelar-network/axelar-core': patch
---

Stop a single `ConfirmGatewayTxs` from filling the downstream queues faster than they drain: cap events per vote at 75, charge the shared setup cost once per tx ID so a batch costs the same as sending the tx IDs one at a time
