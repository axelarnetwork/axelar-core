# Axelar recovery lock

The recovery lock applies on `axelar-dojo-1` from the configured activation height through the last block whose consensus time precedes expiry. The release manifest embeds the wallet list hash, list count, recovery addresses and fee payers. The software upgrade plan and activation window are selected by Axelar governance.

Before tagging, set `activation_height` to the approved height and `expiry_time` to the approved Unix timestamp in seconds. Validate the embedded manifest with the production build configuration.

```sh
AXELAR_VALIDATE_RECOVERY_RELEASE=1 go test -run '^TestRecoveryLockReleaseManifest$' ./app/recoverylock/
```

A listed wallet can send directly to its recovery address, undelegate, withdraw rewards or validator commission to an eligible withdrawal address, or revoke its own authz grant. Set the withdrawal address in a separate transaction before requesting a payout. The address must be the wallet itself or the configured recovery address. Each recovery transaction requires an explicit configured fee payer signature and a positive fee without a fee granter. Axelar's fee denomination policy applies.

A listed wallet may execute a contract exit when the release manifest names its audited checksum and exit kind. The lock checks the checksum when the transaction enters the app and again at execution.
