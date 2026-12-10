package utils

import (
	"context"

	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/axelarnetwork/utils/funcs"
)

// Release162UpgradeKeeper returns the height at which a named upgrade was executed, or 0 if it never was
type Release162UpgradeKeeper interface {
	GetDoneHeight(ctx context.Context, name string) (int64, error)
}

// Release162Enabled reports whether the v1.6.2 behaviour is enabled: batch and vote responses leave out content that
// can differ between nodes, such as error text and the events of nested messages.
func Release162Enabled(ctx sdk.Context, upgrades Release162UpgradeKeeper) bool {
	var legacyUpgradeHeight int64
	switch ctx.ChainID() {
	case "axelar-testnet-lisbon-3":
		legacyUpgradeHeight = 39_980_700
	case "devnet-amplifier":
		legacyUpgradeHeight = 31_928_475
	default:
		return true
	}

	// The upgrade store is read with a separate gas meter, so the check charges no gas to the transaction.
	readCtx := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	if funcs.Must(upgrades.GetDoneHeight(readCtx, "v1.6")) != legacyUpgradeHeight {
		return true
	}

	return funcs.Must(upgrades.GetDoneHeight(readCtx, "v1.6.2")) != 0
}
