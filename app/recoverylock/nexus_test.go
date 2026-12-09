package recoverylock

import (
	"bytes"
	"testing"
	"time"

	"github.com/cosmos/cosmos-sdk/codec/address"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	axelarnet "github.com/axelarnetwork/axelar-core/x/axelarnet/exported"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
)

func TestRecoveryLockNexusRoute(t *testing.T) {
	ac := address.NewBech32Codec(AddressPrefix)
	wallet := sdk.AccAddress(bytes.Repeat([]byte{1}, 20))
	sender, err := ac.BytesToString(wallet)
	require.NoError(t, err)
	lock := &Lock{addr: ac, cfg: &Config{
		chainID: mainnetChainID, activationHeight: 20, expiryTime: 100,
		recoveries: map[string][]byte{string(wallet): bytes.Repeat([]byte{2}, 20)},
	}}
	now := sdk.Context{}.WithChainID(mainnetChainID).WithBlockHeight(20).WithBlockTime(time.Unix(99, 0))
	local := nexus.GeneralMessage{Sender: nexus.CrossChainAddress{Chain: axelarnet.Axelarnet, Address: sender}}
	remote := nexus.GeneralMessage{Sender: nexus.CrossChainAddress{Chain: nexus.Chain{Name: "ethereum"}, Address: sender}}
	calls := 0
	route := lock.NexusRoute(func(sdk.Context, nexus.RoutingContext, nexus.GeneralMessage) error {
		calls++
		return nil
	})
	require.ErrorIs(t, route(now, nexus.RoutingContext{}, local), ErrLocked)
	require.ErrorIs(t, route(now, nexus.RoutingContext{Sender: wallet}, remote), ErrLocked)
	require.ErrorIs(t, route(now, nexus.RoutingContext{FeeGranter: wallet}, remote), ErrLocked)
	require.Zero(t, calls)
	require.NoError(t, route(now, nexus.RoutingContext{}, remote))
	require.NoError(t, route(now.WithBlockHeight(19), nexus.RoutingContext{}, local))
	require.NoError(t, route(now.WithBlockTime(time.Unix(100, 0)), nexus.RoutingContext{}, local))
	require.Equal(t, 3, calls)
}
