package keeper_test

import (
	"testing"

	"cosmossdk.io/log"
	store "cosmossdk.io/store/types"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	paramsKeeper "github.com/cosmos/cosmos-sdk/x/params/keeper"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/app/params"
	"github.com/axelarnetwork/axelar-core/testutils/fake"
	evmKeeper "github.com/axelarnetwork/axelar-core/x/evm/keeper"
	"github.com/axelarnetwork/axelar-core/x/evm/types"
	"github.com/axelarnetwork/axelar-core/x/evm/types/mock"
	types2 "github.com/axelarnetwork/axelar-core/x/multisig/types"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	"github.com/axelarnetwork/utils/funcs"
	. "github.com/axelarnetwork/utils/test"
)

// TestSeedCommandBatchSizeLimit runs the v12 migration handler over several EVM
// chains, including a mixed-case name, and asserts GetParams afterwards. The
// small-limit chains are seeded with values that differ from CreateChain's default
// (110000), so a passing assertion proves the handler actually set them; and
// calling GetParams (which uses GetParamSet) on every chain exercises the path that
// would panic if any chain were left without the new key.
func TestSeedCommandBatchSizeLimit(t *testing.T) {
	var (
		ctx    sdk.Context
		k      *evmKeeper.BaseKeeper
		nexusK *mock.NexusMock
	)

	chains := []nexus.Chain{
		{Name: "arbitrum", Module: types.ModuleName},
		{Name: "linea", Module: types.ModuleName},
		{Name: "filecoin", Module: types.ModuleName},
		{Name: "scroll", Module: types.ModuleName},
		{Name: "Avalanche", Module: types.ModuleName}, // mixed case, no small-limit prefix -> default
		{Name: "ethereum", Module: types.ModuleName},
	}
	expected := map[string]uint32{
		"arbitrum":  80000,
		"linea":     45000,
		"filecoin":  49000,
		"scroll":    99000,
		"Avalanche": uint32(types.DefaultCommandBatchSizeLimit),
		"ethereum":  uint32(types.DefaultCommandBatchSizeLimit),
	}

	Given("an evm keeper with several registered EVM chains", func() {
		encCfg := params.MakeEncodingConfig()
		encCfg.InterfaceRegistry.RegisterImplementations((*codec.ProtoMarshaler)(nil), &types2.MultiSig{})
		paramsK := paramsKeeper.NewKeeper(encCfg.Codec, encCfg.Amino, store.NewKVStoreKey("params"), store.NewKVStoreKey("tparams"))
		ctx = sdk.NewContext(fake.NewMultiStore(), tmproto.Header{}, false, log.NewTestLogger(t))
		k = evmKeeper.NewKeeper(encCfg.Codec, store.NewKVStoreKey("evm"), paramsK)
		k.InitChains(ctx)

		for _, chain := range chains {
			p := types.DefaultParams()[0]
			p.Chain = chain.Name
			funcs.MustNoErr(k.CreateChain(ctx, p))
		}

		nexusK = &mock.NexusMock{
			GetChainsFunc: func(sdk.Context) []nexus.Chain { return chains },
		}
	}).
		When("the commandBatchSizeLimit migration runs", func() {
			funcs.MustNoErr(evmKeeper.SeedCommandBatchSizeLimit(k, nexusK)(ctx))
		}).
		Then("every chain has its seeded limit and GetParams does not panic", func(t *testing.T) {
			for _, chain := range chains {
				ck := funcs.Must(k.ForChain(ctx, chain.Name))
				assert.Equal(t, expected[chain.Name.String()], ck.GetParams(ctx).CommandBatchSizeLimit,
					"chain %s", chain.Name)
			}
		}).
		Run(t)
}
