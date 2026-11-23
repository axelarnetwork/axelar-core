---
'@axelar-network/axelar-core': patch
---

[State Machine Breaking] Register the upgrade plan `v1.6.2`, without store changes and with the default handler, so that chains that already ran the `v1.6` upgrade with v1.6.0/v1.6.1 (testnet and devnet-amplifier) can switch to v1.6.2 through a governance `software-upgrade` proposal.
