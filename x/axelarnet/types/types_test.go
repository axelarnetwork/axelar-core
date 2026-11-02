package types_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/x/axelarnet/types"
)

func TestParseIBCPath(t *testing.T) {
	t.Run("splits a direct path into port and channel", func(t *testing.T) {
		port, channel, err := types.ParseIBCPath("transfer/channel-12")
		assert.NoError(t, err)
		assert.Equal(t, "transfer", port)
		assert.Equal(t, "channel-12", channel)
	})

	t.Run("round-trips NewIBCPath", func(t *testing.T) {
		port, channel, err := types.ParseIBCPath(types.NewIBCPath("wasm.axelar1abc", "channel-3"))
		assert.NoError(t, err)
		assert.Equal(t, "wasm.axelar1abc", port)
		assert.Equal(t, "channel-3", channel)
	})

	for _, path := range []string{"", "transfer", "transfer/channel-0/extra"} {
		t.Run("rejects "+path, func(t *testing.T) {
			_, _, err := types.ParseIBCPath(path)
			assert.Error(t, err)
		})
	}

	// an empty port or channel has the right shape; ValidateIBCPath is what rejects it on write
	for _, path := range []string{"/channel-0", "transfer/"} {
		t.Run("accepts the shape of "+path+" but ValidateIBCPath rejects it", func(t *testing.T) {
			_, _, err := types.ParseIBCPath(path)
			assert.NoError(t, err)
			assert.Error(t, types.ValidateIBCPath(path))
		})
	}
}
