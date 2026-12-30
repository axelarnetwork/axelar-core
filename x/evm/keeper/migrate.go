package keeper

import (
	"strings"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/axelarnetwork/axelar-core/utils"
	"github.com/axelarnetwork/axelar-core/x/evm/types"
	"github.com/axelarnetwork/utils/slices"
)

// NoOpMigration performs no store migration. Replace it in the AlwaysMigrateBytecode
// registration (and bump ConsensusVersion) when a store migration is needed.
func NoOpMigration(_ sdk.Context) error {
	return nil
}

// The commandBatchSizeLimit for chain families whose destination has a per-transaction
// size limit below the go-ethereum family's 128 KB.
var commandBatchSizeLimitSeed = map[string]uint32{
	"linea":    45000, // 60 KiB per-tx limit
	"filecoin": 49000, // 64 KiB per-tx limit
	"arbitrum": 80000, // 95 KiB per-tx limit
	"scroll":   99000, // 114 KiB per-tx limit
}

// commandBatchSizeLimitFor resolves the seed budget for a registered chain name.
func commandBatchSizeLimitFor(chainName string) uint32 {
	name := strings.ToLower(chainName)
	for prefix, seed := range commandBatchSizeLimitSeed {
		if strings.HasPrefix(name, prefix) {
			return seed
		}
	}

	return uint32(types.DefaultCommandBatchSizeLimit)
}

// Seeds the commandBatchSizeLimit param for every existing EVM chain.
func SeedCommandBatchSizeLimit(k *BaseKeeper, n types.Nexus) func(ctx sdk.Context) error {
	return func(ctx sdk.Context) error {
		for _, chain := range slices.Filter(n.GetChains(ctx), types.IsEVMChain) {
			ck, err := k.ForChain(ctx, chain.Name)
			if err != nil {
				return err
			}

			ck.(chainKeeper).getSubspace().Set(ctx, types.KeyCommandBatchSizeLimit, commandBatchSizeLimitFor(chain.Name.String()))
		}

		return nil
	}
}

// AlwaysMigrateBytecode migrates contracts bytecode for all evm chains (CRUCIAL, DO NOT DELETE AND ALWAYS REGISTER)
func AlwaysMigrateBytecode(k *BaseKeeper, n types.Nexus, otherMigrations func(ctx sdk.Context) error) func(ctx sdk.Context) error {
	return func(ctx sdk.Context) error {
		// migrate contracts bytecode (CRUCIAL AND DO NOT DELETE) for all evm chains
		for _, chain := range slices.Filter(n.GetChains(ctx), types.IsEVMChain) {
			ck, err := k.ForChain(ctx, chain.Name)
			if err != nil {
				return err
			}
			if err := migrateContractsBytecode(ctx, ck.(chainKeeper)); err != nil {
				return err
			}
		}

		return otherMigrations(ctx)
	}
}

// this function migrates the contracts bytecode to the latest for every existing
// EVM chain. It's crucial whenever contracts are changed between versions.
// DO NOT DELETE
func migrateContractsBytecode(ctx sdk.Context, ck chainKeeper) error {
	bzToken, err := utils.HexDecode(types.Token)
	if err != nil {
		return err
	}

	bzBurnable, err := utils.HexDecode(types.Burnable)
	if err != nil {
		return err
	}

	subspace := ck.getSubspace()
	subspace.Set(ctx, types.KeyToken, bzToken)
	subspace.Set(ctx, types.KeyBurnable, bzBurnable)

	return nil
}
