---
'@axelar-network/axelar-core': patch
---

Only render block messages in `LogMsgDecorator` when debug logging is enabled, and report a marshalling failure in the log line instead of panicking.
