package utils_test

import (
	"context"
	"testing"

	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/testutils/fake"
	"github.com/axelarnetwork/axelar-core/utils"
)

// fakeUpgrades charges gas on the context it is given, like a store read would
type fakeUpgrades struct {
	done  map[string]int64
	reads int
}

func (f *fakeUpgrades) GetDoneHeight(ctx context.Context, name string) (int64, error) {
	f.reads++
	sdk.UnwrapSDKContext(ctx).GasMeter().ConsumeGas(1000, "read done upgrade")
	return f.done[name], nil
}

func TestRelease162Enabled(t *testing.T) {
	const legacyChainID, legacyUpgradeHeight = "axelar-testnet-lisbon-3", int64(39_980_700)
	newCtx := func(chainID string) sdk.Context {
		return sdk.NewContext(fake.NewMultiStore(), tmproto.Header{ChainID: chainID}, false, log.NewTestLogger(t)).
			WithGasMeter(storetypes.NewGasMeter(1_000_000))
	}

	t.Run("chains that never ran a legacy release are enabled without reading state", func(t *testing.T) {
		upgrades := &fakeUpgrades{done: map[string]int64{"v1.6": legacyUpgradeHeight}}

		assert.True(t, utils.Release162Enabled(newCtx("axelar-dojo-1"), upgrades))
		assert.True(t, utils.Release162Enabled(newCtx(""), upgrades))
		assert.Zero(t, upgrades.reads)
	})

	t.Run("a legacy chain is disabled until it executes the v1.6.2 upgrade", func(t *testing.T) {
		upgrades := &fakeUpgrades{done: map[string]int64{"v1.6": legacyUpgradeHeight}}

		ctx := newCtx(legacyChainID)
		assert.False(t, utils.Release162Enabled(ctx, upgrades))

		upgrades.done["v1.6.2"] = legacyUpgradeHeight + 500_000
		assert.True(t, utils.Release162Enabled(ctx, upgrades))

		// gas used is part of the hashed tx result and must match what the legacy release charged
		assert.NotZero(t, upgrades.reads)
		assert.Zero(t, ctx.GasMeter().GasConsumed())
	})

	t.Run("a legacy chain ID whose v1.6 upgrade ran at another height is enabled", func(t *testing.T) {
		for _, height := range []int64{0, legacyUpgradeHeight - 1, legacyUpgradeHeight + 1} {
			upgrades := &fakeUpgrades{done: map[string]int64{"v1.6": height}}

			assert.True(t, utils.Release162Enabled(newCtx(legacyChainID), upgrades), "v1.6 at height %d", height)
		}
	})
}
