package types_test

import (
	"math/big"
	"strings"
	"testing"

	"cosmossdk.io/math"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/x/evm/types"
)

// buildCommands returns n approveContractCall commands with the given source
// sender, mirroring what an inbound GMP/ITS transfer produces.
func buildCommands(t *testing.T, n int, sender string) []types.Command {
	t.Helper()
	chainID := math.NewInt(1)
	cmds := make([]types.Command, n)
	for i := 0; i < n; i++ {
		cmds[i] = types.NewApproveContractCallCommandGeneric(
			chainID,
			"key",
			common.BytesToAddress([]byte{byte(i), byte(i >> 8)}),
			common.BigToHash(big.NewInt(int64(i))),
			common.BigToHash(big.NewInt(int64(i*7+1))),
			"Avalanche",
			sender,
			uint64(i),
			strings.Repeat("a", 10),
		)
	}
	return cmds
}

// TestMarginalBatchDataSizeIsExact pins the size accounting to the real ABI
// encoding.
func TestMarginalBatchDataSizeIsExact(t *testing.T) {
	for _, sender := range []string{
		"0x" + strings.Repeat("ab", 20), // 42-char EVM address
		strings.Repeat("a", 66),         // longer source address
		strings.Repeat("a", 200),        // pathological
	} {
		for _, n := range []int{1, 2, 10, 50, 216, 300} {
			cmds := buildCommands(t, n, sender)

			meta, err := types.NewCommandBatchMetadata(1, math.NewInt(1), "key", cmds)
			assert.NoError(t, err)

			predicted := types.CommandBatchDataBaseSize
			for _, c := range cmds {
				predicted += c.MarginalBatchDataSize()
			}

			assert.Equal(t, len(meta.Data), predicted,
				"n=%d senderLen=%d: predicted size must match encoded data", n, len(sender))
		}
	}
}
