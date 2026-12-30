package app

import (
	"os"
	"testing"

	"cosmossdk.io/log"
	"cosmossdk.io/store/prefix"
	upgradekeeper "cosmossdk.io/x/upgrade/keeper"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/CosmWasm/wasmd/x/wasm"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	"github.com/cosmos/cosmos-sdk/types/module"
	authzkeeper "github.com/cosmos/cosmos-sdk/x/authz/keeper"
	paramstypes "github.com/cosmos/cosmos-sdk/x/params/types"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/axelarnetwork/axelar-core/utils/key"
	evmKeeper "github.com/axelarnetwork/axelar-core/x/evm/keeper"
	evmTypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	feepolicyKeeper "github.com/axelarnetwork/axelar-core/x/feepolicy/keeper"
	feepolicyTypes "github.com/axelarnetwork/axelar-core/x/feepolicy/types"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	nexusKeeper "github.com/axelarnetwork/axelar-core/x/nexus/keeper"
	nexusTypes "github.com/axelarnetwork/axelar-core/x/nexus/types"
	tss "github.com/axelarnetwork/axelar-core/x/tss/exported"
	"github.com/axelarnetwork/utils/funcs"
)

// TestV15Upgrade guards the v1.5 upgrade entry. The deleted-stores list is
// applied verbatim at the upgrade height, so a wrong or extra store here would
// brick nodes during the upgrade. The handler registration is verified against
// a constructed app, since setUpgradeBehaviour runs at construction.
func TestV15Upgrade(t *testing.T) {
	var v15 *chainUpgrade
	for i := range chainUpgrades {
		if chainUpgrades[i].name == "v1.5" {
			v15 = &chainUpgrades[i]
		}
	}
	require.NotNil(t, v15, "v1.5 must be in the upgrade registry")

	assert.Equal(t, []string{"capability", "crisis"}, v15.storeUpgrades.Deleted)
	assert.Equal(t, []string{"authz"}, v15.storeUpgrades.Added)
	assert.Empty(t, v15.storeUpgrades.Renamed)

	WasmEnabled, IBCWasmHooksEnabled = "true", "false"
	t.Cleanup(func() { funcs.MustNoErr(os.RemoveAll("wasm")) })

	axelarApp := NewAxelarApp(
		log.NewTestLogger(t),
		dbm.NewMemDB(),
		nil,
		true,
		MakeEncodingConfig(),
		simtestutil.EmptyAppOptions{},
		[]wasm.Option{},
	)

	assert.True(t, GetKeeper[upgradekeeper.Keeper](axelarApp.Keepers).HasHandler("v1.5"))

	assert.NotNil(t, GetKeeper[authzkeeper.Keeper](axelarApp.Keepers))
	assert.Contains(t, axelarApp.Keys, "authz")
	assert.Contains(t, axelarApp.mm.GetVersionMap(), "authz")
}

// TestV15UpgradeSeedsFeeDenomsFromBondDenom checks that the v1.5 handler leaves
// the new x/feepolicy allowlist holding the chain's own bond denom instead of the
// uaxl hardcoded in the module's default genesis.
func TestV15UpgradeSeedsFeeDenomsFromBondDenom(t *testing.T) {
	WasmEnabled, IBCWasmHooksEnabled = "true", "false"
	t.Cleanup(func() { funcs.MustNoErr(os.RemoveAll("wasm")) })

	axelarApp := NewAxelarApp(
		log.NewTestLogger(t),
		dbm.NewMemDB(),
		nil,
		true,
		MakeEncodingConfig(),
		simtestutil.EmptyAppOptions{},
		[]wasm.Option{},
	)

	ctx := axelarApp.NewUncachedContext(false, cmtproto.Header{})

	stakingK := GetKeeper[stakingkeeper.Keeper](axelarApp.Keepers)
	stakingParams := stakingtypes.DefaultParams()
	stakingParams.BondDenom = "utest"
	require.NoError(t, stakingK.SetParams(ctx, stakingParams))

	// pretend every module but the brand new x/feepolicy is already at its
	// current version, so the upgrade only runs the feepolicy initialization
	fromVM := axelarApp.mm.GetVersionMap()
	delete(fromVM, feepolicyTypes.ModuleName)

	// only x/feepolicy's InitGenesis runs, so the configurator does not need any
	// registered module migrations
	configurator := module.NewConfigurator(axelarApp.appCodec, axelarApp.MsgServiceRouter(), axelarApp.GRPCQueryRouter())

	handler := v15UpgradeHandler(axelarApp, configurator, axelarApp.Keepers)
	toVM, err := handler(ctx, upgradetypes.Plan{Name: "v1.5"}, fromVM)
	require.NoError(t, err)
	assert.Equal(t, axelarApp.mm.GetVersionMap(), toVM)

	assert.Equal(t, []string{"utest"}, GetKeeper[feepolicyKeeper.Keeper](axelarApp.Keepers).GetAllowedFeeDenoms(ctx))
}

// TestV16Upgrade guards the v1.6 upgrade entry: it must not change any stores,
// and its handler must be registered.
func TestV16Upgrade(t *testing.T) {
	var v16 *chainUpgrade
	for i := range chainUpgrades {
		if chainUpgrades[i].name == "v1.6" {
			v16 = &chainUpgrades[i]
		}
	}
	require.NotNil(t, v16, "v1.6 must be in the upgrade registry")

	assert.Empty(t, v16.storeUpgrades.Added)
	assert.Empty(t, v16.storeUpgrades.Deleted)
	assert.Empty(t, v16.storeUpgrades.Renamed)

	WasmEnabled, IBCWasmHooksEnabled = "true", "false"
	t.Cleanup(func() { funcs.MustNoErr(os.RemoveAll("wasm")) })

	axelarApp := NewAxelarApp(
		log.NewTestLogger(t),
		dbm.NewMemDB(),
		nil,
		true,
		MakeEncodingConfig(),
		simtestutil.EmptyAppOptions{},
		[]wasm.Option{},
	)

	assert.True(t, GetKeeper[upgradekeeper.Keeper](axelarApp.Keepers).HasHandler("v1.6"))
}

// TestV16UpgradeRaisesEndBlockerLimits checks that the v1.6 handler raises the
// nexus and every evm chain's end blocker limit, and leaves the other params
// untouched.
func TestV16UpgradeRaisesEndBlockerLimits(t *testing.T) {
	WasmEnabled, IBCWasmHooksEnabled = "true", "false"
	t.Cleanup(func() { funcs.MustNoErr(os.RemoveAll("wasm")) })

	axelarApp := NewAxelarApp(
		log.NewTestLogger(t),
		dbm.NewMemDB(),
		nil,
		true,
		MakeEncodingConfig(),
		simtestutil.EmptyAppOptions{},
		[]wasm.Option{},
	)

	ctx := axelarApp.NewUncachedContext(false, cmtproto.Header{})

	nexusK := GetKeeper[nexusKeeper.Keeper](axelarApp.Keepers)
	nexusParams := nexusTypes.DefaultParams()
	nexusParams.EndBlockerLimit = 50
	nexusK.SetParams(ctx, nexusParams)

	evmK := GetKeeper[evmKeeper.BaseKeeper](axelarApp.Keepers)
	evmChains := []nexus.ChainName{"Ethereum", "linea", "Avalanche"}
	before := make(map[nexus.ChainName]evmTypes.Params)
	for i, name := range evmChains {
		nexusK.SetChain(ctx, nexus.Chain{Name: name, KeyType: tss.Multisig, Module: evmTypes.ModuleName})

		p := evmTypes.DefaultParams()[0]
		p.Chain = name
		p.EndBlockerLimit = int64(20 + 30*i)
		require.NoError(t, evmK.CreateChain(ctx, p))
		before[name] = p
	}

	// every module is already at its current version, so only the limits change
	fromVM := axelarApp.mm.GetVersionMap()
	configurator := module.NewConfigurator(axelarApp.appCodec, axelarApp.MsgServiceRouter(), axelarApp.GRPCQueryRouter())

	handler := v16UpgradeHandler(axelarApp, configurator, axelarApp.Keepers)
	toVM, err := handler(ctx, upgradetypes.Plan{Name: "v1.6"}, fromVM)
	require.NoError(t, err)
	assert.Equal(t, axelarApp.mm.GetVersionMap(), toVM)

	expectedNexus := nexusParams
	expectedNexus.EndBlockerLimit = 300
	assert.Equal(t, expectedNexus, nexusK.GetParams(ctx))

	for _, name := range evmChains {
		ck, err := evmK.ForChain(ctx, name)
		require.NoError(t, err)

		expected := before[name]
		expected.EndBlockerLimit = 300
		assert.Equal(t, expected, ck.GetParams(ctx), "chain %s", name)
	}
}

// TestV16UpgradeRunsAfterEVMMigration runs the registered v1.6 handler on evm
// chains whose params predate commandBatchSizeLimit, as on every network before
// the upgrade. It fails if the limits are set before the evm migration (11->12)
// has seeded that key, because reading the chain params would then panic.
func TestV16UpgradeRunsAfterEVMMigration(t *testing.T) {
	WasmEnabled, IBCWasmHooksEnabled = "true", "false"
	t.Cleanup(func() { funcs.MustNoErr(os.RemoveAll("wasm")) })

	axelarApp := NewAxelarApp(
		log.NewTestLogger(t),
		dbm.NewMemDB(),
		nil,
		true,
		MakeEncodingConfig(),
		simtestutil.EmptyAppOptions{},
		[]wasm.Option{},
	)

	ctx := axelarApp.NewUncachedContext(false, cmtproto.Header{})

	nexusK := GetKeeper[nexusKeeper.Keeper](axelarApp.Keepers)
	nexusK.SetParams(ctx, nexusTypes.DefaultParams())

	evmK := GetKeeper[evmKeeper.BaseKeeper](axelarApp.Keepers)
	evmChains := []nexus.ChainName{"Ethereum", "scroll"}
	for _, name := range evmChains {
		nexusK.SetChain(ctx, nexus.Chain{Name: name, KeyType: tss.Multisig, Module: evmTypes.ModuleName})

		p := evmTypes.DefaultParams()[0]
		p.Chain = name
		p.EndBlockerLimit = 20
		require.NoError(t, evmK.CreateChain(ctx, p))

		// drop the param that only exists from v1.6 on
		subspace := key.FromStr(evmTypes.ModuleName).Append(key.From(name)).String()
		prefix.NewStore(ctx.KVStore(axelarApp.Keys[paramstypes.StoreKey]), append([]byte(subspace), '/')).
			Delete(evmTypes.KeyCommandBatchSizeLimit)

		ck := funcs.Must(evmK.ForChain(ctx, name))
		require.Panics(t, func() { ck.GetParams(ctx) }, "chain %s must miss commandBatchSizeLimit before the upgrade", name)
	}

	// every module is at its current version except evm, which still needs 11->12
	upgradeK := GetKeeper[upgradekeeper.Keeper](axelarApp.Keepers)
	fromVM := axelarApp.mm.GetVersionMap()
	fromVM[evmTypes.ModuleName] = 11
	require.NoError(t, upgradeK.SetModuleVersionMap(ctx, fromVM))

	require.NoError(t, upgradeK.ApplyUpgrade(ctx, upgradetypes.Plan{Name: "v1.6", Height: ctx.BlockHeight()}))

	assert.EqualValues(t, 300, nexusK.GetParams(ctx).EndBlockerLimit)

	expectedBatchSizeLimit := map[nexus.ChainName]uint32{
		"Ethereum": evmTypes.DefaultCommandBatchSizeLimit,
		"scroll":   99000,
	}
	for _, name := range evmChains {
		params := funcs.Must(evmK.ForChain(ctx, name)).GetParams(ctx)
		assert.EqualValues(t, 300, params.EndBlockerLimit, "chain %s", name)
		assert.Equal(t, expectedBatchSizeLimit[name], params.CommandBatchSizeLimit, "chain %s", name)
	}
}

// TestV162UpgradeEntry guards the v1.6.2 upgrade entry: it must not change any
// stores, runs the default handler, and both v1.6 and v1.6.2 stay registered,
// so mainnet upgrades from v1.5 with v1.6 and the testnets switch with v1.6.2.
func TestV162UpgradeEntry(t *testing.T) {
	var v162 *chainUpgrade
	for i := range chainUpgrades {
		if chainUpgrades[i].name == "v1.6.2" {
			v162 = &chainUpgrades[i]
		}
	}
	require.NotNil(t, v162, "v1.6.2 must be in the upgrade registry")

	assert.Empty(t, v162.storeUpgrades.Added)
	assert.Empty(t, v162.storeUpgrades.Deleted)
	assert.Empty(t, v162.storeUpgrades.Renamed)
	assert.Nil(t, v162.createHandler)

	WasmEnabled, IBCWasmHooksEnabled = "true", "false"
	t.Cleanup(func() { funcs.MustNoErr(os.RemoveAll("wasm")) })

	axelarApp := NewAxelarApp(
		log.NewTestLogger(t),
		dbm.NewMemDB(),
		nil,
		true,
		MakeEncodingConfig(),
		simtestutil.EmptyAppOptions{},
		[]wasm.Option{},
	)

	upgradeKeeper := GetKeeper[upgradekeeper.Keeper](axelarApp.Keepers)
	assert.True(t, upgradeKeeper.HasHandler("v1.6"))
	assert.True(t, upgradeKeeper.HasHandler("v1.6.2"))
}
