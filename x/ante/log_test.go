package ante_test

import (
	"testing"

	"cosmossdk.io/log"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	abciproto "github.com/cometbft/cometbft/proto/tendermint/types"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/app"
	"github.com/axelarnetwork/axelar-core/testutils/fake"
	"github.com/axelarnetwork/axelar-core/x/ante"
)

func undecodableAnyMsg() sdk.Msg {
	coin := append([]byte{0x0a, 4}, []byte("uaxl")...) // Coin.denom
	coin = append(coin, 0x12, 3)                       // Coin.amount, length 3
	coin = append(coin, []byte("abc")...)
	value := append([]byte{0x1a, byte(len(coin))}, coin...) // MsgSend.amount

	return &upgradetypes.MsgSoftwareUpgrade{
		Authority: "axelar1zxvxjsqgpthrsjy2x5e6nzsnrdfhzvkey4r3uj",
		Plan: upgradetypes.Plan{
			Name:                "test",
			Height:              100,
			UpgradedClientState: &codectypes.Any{TypeUrl: "/cosmos.bank.v1beta1.MsgSend", Value: value},
		},
	}
}

func wellFormedMsg() sdk.Msg {
	return &upgradetypes.MsgSoftwareUpgrade{
		Authority: "axelar1zxvxjsqgpthrsjy2x5e6nzsnrdfhzvkey4r3uj",
		Plan:      upgradetypes.Plan{Name: "test", Height: 100},
	}
}

func TestLogMsgDecorator_AnteHandle(t *testing.T) {
	cdc := app.MakeEncodingConfig().Codec

	newCtx := func(isCheckTx bool) sdk.Context {
		return sdk.NewContext(fake.NewMultiStore(), abciproto.Header{Height: 10}, isCheckTx, log.NewTestLogger(t))
	}

	// next records whether the rest of the chain was reached
	var reached bool
	next := func(ctx sdk.Context, msgs []sdk.Msg, simulate bool) (sdk.Context, error) {
		reached = true
		return ctx, nil
	}

	decorator := ante.NewLogMsgDecorator(cdc)

	t.Run("logs a well-formed message", func(t *testing.T) {
		reached = false
		assert.NotPanics(t, func() {
			_, err := decorator.AnteHandle(newCtx(false), []sdk.Msg{wellFormedMsg()}, false, next)
			assert.NoError(t, err)
		})
		assert.True(t, reached)
	})

	t.Run("a message that cannot be marshalled does not panic", func(t *testing.T) {
		reached = false
		assert.NotPanics(t, func() {
			_, err := decorator.AnteHandle(newCtx(false), []sdk.Msg{undecodableAnyMsg()}, false, next)
			assert.NoError(t, err)
		})
		assert.True(t, reached)
	})

	t.Run("one unmarshallable message does not stop the others", func(t *testing.T) {
		reached = false
		msgs := []sdk.Msg{wellFormedMsg(), undecodableAnyMsg(), wellFormedMsg()}
		assert.NotPanics(t, func() {
			_, err := decorator.AnteHandle(newCtx(false), msgs, false, next)
			assert.NoError(t, err)
		})
		assert.True(t, reached)
	})
}
