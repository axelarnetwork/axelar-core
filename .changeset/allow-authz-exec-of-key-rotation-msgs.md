---
'@axelar-network/axelar-core': minor
---

[State Machine Breaking] Allow an authz `MsgExec` to wrap `StartKeygenRequest` and `CreateTransferOperatorshipRequest`, so a chain management account can delegate key rotation to another key. The granter must still hold `ROLE_CHAIN_MANAGEMENT`
