package keeper

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/x/evm/types"
)

// TestCommandBatchSizeLimitSeedValuesAreValid guards the v12 migration's seed
// table: every value must pass param validation and, since the table only lists
// chains with a smaller-than-default per-transaction limit, must not exceed the
// default budget.
func TestCommandBatchSizeLimitSeedValuesAreValid(t *testing.T) {
	p := types.DefaultParams()[0]
	assert.NoError(t, p.Validate())

	for name, v := range commandBatchSizeLimitSeed {
		p.CommandBatchSizeLimit = v
		assert.NoError(t, p.Validate(), "seed for %q must be a valid command batch size limit", name)
		assert.LessOrEqual(t, v, uint32(types.DefaultCommandBatchSizeLimit),
			"small-chain seed for %q must not exceed the default budget", name)
	}
}

// TestCommandBatchSizeLimitFor pins that a single seed entry resolves the chain
// family across networks (bare mainnet names and suffixed testnet names) and that
// unlisted chains fall back to the default.
func TestCommandBatchSizeLimitFor(t *testing.T) {
	assert.Equal(t, commandBatchSizeLimitSeed["arbitrum"], commandBatchSizeLimitFor("arbitrum"))
	assert.Equal(t, commandBatchSizeLimitSeed["arbitrum"], commandBatchSizeLimitFor("arbitrum-sepolia"))
	assert.Equal(t, commandBatchSizeLimitSeed["linea"], commandBatchSizeLimitFor("Linea"))
	assert.Equal(t, commandBatchSizeLimitSeed["linea"], commandBatchSizeLimitFor("linea-sepolia"))
	assert.Equal(t, commandBatchSizeLimitSeed["filecoin"], commandBatchSizeLimitFor("filecoin"))
	assert.Equal(t, commandBatchSizeLimitSeed["filecoin"], commandBatchSizeLimitFor("filecoin-2"))
	assert.Equal(t, commandBatchSizeLimitSeed["scroll"], commandBatchSizeLimitFor("scroll"))
	assert.Equal(t, commandBatchSizeLimitSeed["scroll"], commandBatchSizeLimitFor("scroll-sepolia"))

	// 128 KB chains and anything unlisted take the default
	for _, name := range []string{"ethereum", "ethereum-sepolia", "Avalanche", "polygon", "base", "binance"} {
		assert.Equal(t, uint32(types.DefaultCommandBatchSizeLimit), commandBatchSizeLimitFor(name),
			"%q should take the default budget", name)
	}
}
