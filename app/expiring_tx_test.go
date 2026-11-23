package app_test

import (
	"context"
	"testing"
	"time"

	errorsmod "cosmossdk.io/errors"
	sdkmath "cosmossdk.io/math"
	"cosmossdk.io/x/feegrant"
	abci "github.com/cometbft/cometbft/abci/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	authante "github.com/cosmos/cosmos-sdk/x/auth/ante"
	authkeeper "github.com/cosmos/cosmos-sdk/x/auth/keeper"
	authsign "github.com/cosmos/cosmos-sdk/x/auth/signing"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/axelarnetwork/utils/funcs"
)

// txWithTimeout signs a bank send from the signer with the given fee, timeouts and fee granter (none if nil)
func (c *testChain) txWithTimeout(signer *testAccount, fee sdk.Coins, timeoutHeight uint64, timeoutTimestamp time.Time, granter sdk.AccAddress) []byte {
	acc := getKeeper[authkeeper.AccountKeeper](c).GetAccount(c.ctx(), signer.addr)
	require.NotNil(c.t, acc)

	signMode := signing.SignMode_SIGN_MODE_DIRECT
	sig := signing.SignatureV2{
		PubKey:   signer.priv.PubKey(),
		Data:     &signing.SingleSignatureData{SignMode: signMode},
		Sequence: acc.GetSequence(),
	}

	builder := c.encCfg.TxConfig.NewTxBuilder()
	require.NoError(c.t, builder.SetMsgs(banktypes.NewMsgSend(signer.addr, c.validatorOwner.addr, sdk.NewCoins(sdk.NewInt64Coin(feeDenom, 1)))))
	require.NoError(c.t, builder.SetSignatures(sig))
	builder.SetFeeAmount(fee)
	builder.SetGasLimit(10_000_000)
	builder.SetTimeoutHeight(timeoutHeight)
	builder.SetTimeoutTimestamp(timeoutTimestamp)
	builder.SetFeeGranter(granter)

	signBytes := funcs.Must(authsign.GetSignBytesAdapter(context.Background(), c.encCfg.TxConfig.SignModeHandler(), signMode,
		authsign.SignerData{
			Address:       signer.addr.String(),
			ChainID:       testChainID,
			AccountNumber: acc.GetAccountNumber(),
			Sequence:      acc.GetSequence(),
			PubKey:        signer.priv.PubKey(),
		}, builder.GetTx()))
	sig.Data.(*signing.SingleSignatureData).Signature = funcs.Must(signer.priv.Sign(signBytes))
	require.NoError(c.t, builder.SetSignatures(sig))

	return funcs.Must(c.encCfg.TxConfig.TxEncoder()(builder.GetTx()))
}

func (c *testChain) recheckTx(tx []byte) *abci.ResponseCheckTx {
	return funcs.Must(c.app.CheckTx(&abci.RequestCheckTx{Tx: tx, Type: abci.CheckTxType_Recheck}))
}

func TestExpiringTx(t *testing.T) {
	fee := sdk.NewCoins(sdk.NewInt64Coin(feeDenom, 1_000))

	t.Run("a tx expiring at the last committed height is rejected in CheckTx", func(t *testing.T) {
		c := newTestChain(t)

		res := c.checkTx(c.txWithTimeout(c.user, fee, uint64(c.height()), time.Time{}, nil))
		assertABCIError(t, sdkerrors.ErrTxTimeoutHeight, res.Codespace, res.Code, res.Log)
	})

	t.Run("a tx expiring at the last committed block time is rejected in CheckTx", func(t *testing.T) {
		c := newTestChain(t)

		res := c.checkTx(c.txWithTimeout(c.user, fee, 0, c.time, nil))
		assertABCIError(t, sdkerrors.ErrTxTimeout, res.Codespace, res.Code, res.Log)
	})

	t.Run("such a tx fails in the block without paying its fee, which is why it must stay out of the mempool", func(t *testing.T) {
		c := newTestChain(t)
		balance := c.balanceOf(c.user.addr, feeDenom)

		results := c.nextBlock(c.txWithTimeout(c.user, fee, uint64(c.height()), time.Time{}, nil))
		require.Len(t, results, 1)
		assertABCIError(t, sdkerrors.ErrTxTimeoutHeight, results[0].Codespace, results[0].Code, results[0].Log)
		assert.Equal(t, balance, c.balanceOf(c.user.addr, feeDenom))
	})

	t.Run("a tx expiring at the next height is admitted and executes", func(t *testing.T) {
		c := newTestChain(t)
		balance := c.balanceOf(c.user.addr, feeDenom)
		tx := c.txWithTimeout(c.user, fee, uint64(c.height()+1), c.time.Add(authante.CheckTxExpiryMargin+time.Second), nil)

		res := c.checkTx(tx)
		require.True(t, res.IsOK(), res.Log)

		results := c.nextBlock(tx)
		require.Len(t, results, 1)
		assert.True(t, results[0].IsOK(), results[0].Log)
		assert.Equal(t, balance.Sub(fee.AmountOf(feeDenom)).Sub(sdkmath.OneInt()), c.balanceOf(c.user.addr, feeDenom))
	})

	t.Run("a tx left in the mempool is dropped on recheck once it expires at the committed height", func(t *testing.T) {
		c := newTestChain(t)
		byHeight := c.txWithTimeout(c.user, fee, uint64(c.height()+1), time.Time{}, nil)

		require.True(t, c.checkTx(byHeight).IsOK())

		c.nextBlock()

		res := c.recheckTx(byHeight)
		assertABCIError(t, sdkerrors.ErrTxTimeoutHeight, res.Codespace, res.Code, res.Log)
	})

	t.Run("a tx without timeouts is unaffected", func(t *testing.T) {
		c := newTestChain(t)

		res := c.checkTx(c.txWithTimeout(c.user, fee, 0, time.Time{}, nil))
		assert.True(t, res.IsOK(), res.Log)
	})
}

func TestExpiryMargin(t *testing.T) {
	fee := sdk.NewCoins(sdk.NewInt64Coin(feeDenom, 1_000))

	t.Run("a tx whose timeout timestamp is within the margin is rejected in CheckTx", func(t *testing.T) {
		c := newTestChain(t)

		res := c.checkTx(c.txWithTimeout(c.user, fee, 0, c.time.Add(authante.CheckTxExpiryMargin-time.Nanosecond), nil))
		assertABCIError(t, sdkerrors.ErrTxTimeout, res.Codespace, res.Code, res.Log)
	})

	t.Run("a tx whose timeout timestamp is at the margin is rejected in CheckTx", func(t *testing.T) {
		c := newTestChain(t)

		res := c.checkTx(c.txWithTimeout(c.user, fee, 0, c.time.Add(authante.CheckTxExpiryMargin), nil))
		assertABCIError(t, sdkerrors.ErrTxTimeout, res.Codespace, res.Code, res.Log)
	})

	t.Run("a tx whose timeout timestamp is beyond the margin is admitted and executes", func(t *testing.T) {
		c := newTestChain(t)
		tx := c.txWithTimeout(c.user, fee, 0, c.time.Add(authante.CheckTxExpiryMargin+time.Nanosecond), nil)

		res := c.checkTx(tx)
		require.True(t, res.IsOK(), res.Log)

		results := c.nextBlock(tx)
		require.Len(t, results, 1)
		assert.True(t, results[0].IsOK(), results[0].Log)
	})

	t.Run("a tx left in the mempool is dropped on recheck once its timeout timestamp is within the margin", func(t *testing.T) {
		c := newTestChain(t)
		tx := c.txWithTimeout(c.chainManager, fee, 0, c.time.Add(authante.CheckTxExpiryMargin+2*time.Second), nil)

		require.True(t, c.checkTx(tx).IsOK())

		c.nextBlock()
		res := c.recheckTx(tx)
		require.True(t, res.IsOK(), res.Log)

		c.nextBlock()
		res = c.recheckTx(tx)
		assertABCIError(t, sdkerrors.ErrTxTimeout, res.Codespace, res.Code, res.Log)
	})

	t.Run("a tx whose fee grant expires within the margin is rejected in CheckTx", func(t *testing.T) {
		c := newTestChain(t)
		c.grantFeeAllowance(c.chainManager, c.user, c.time.Add(time.Second+authante.CheckTxExpiryMargin-time.Nanosecond), nil)

		res := c.checkTx(c.txWithTimeout(c.user, fee, 0, time.Time{}, c.chainManager.addr))
		assertABCIError(t, feegrant.ErrFeeLimitExpired, res.Codespace, res.Code, res.Log)
	})

	t.Run("a tx whose fee grant expires at the margin is admitted and paid by the granter", func(t *testing.T) {
		c := newTestChain(t)
		c.grantFeeAllowance(c.chainManager, c.user, c.time.Add(time.Second+authante.CheckTxExpiryMargin), nil)
		granterBalance := c.balanceOf(c.chainManager.addr, feeDenom)
		tx := c.txWithTimeout(c.user, fee, 0, time.Time{}, c.chainManager.addr)

		res := c.checkTx(tx)
		require.True(t, res.IsOK(), res.Log)

		results := c.nextBlock(tx)
		require.Len(t, results, 1)
		assert.True(t, results[0].IsOK(), results[0].Log)
		assert.Equal(t, granterBalance.Sub(fee.AmountOf(feeDenom)), c.balanceOf(c.chainManager.addr, feeDenom))
	})

	t.Run("a tx using a fee grant without expiry is admitted", func(t *testing.T) {
		c := newTestChain(t)
		c.grantFeeAllowance(c.chainManager, c.user, time.Time{}, nil)

		res := c.checkTx(c.txWithTimeout(c.user, fee, 0, time.Time{}, c.chainManager.addr))
		assert.True(t, res.IsOK(), res.Log)
	})

	t.Run("a tx left in the mempool is dropped on recheck once its fee grant expires within the margin", func(t *testing.T) {
		c := newTestChain(t)
		// the grant block takes 1s, so the grant expires 1.5s beyond the margin from the block after it
		c.grantFeeAllowance(c.chainManager, c.user, c.time.Add(time.Second+authante.CheckTxExpiryMargin+1500*time.Millisecond), nil)
		tx := c.txWithTimeout(c.user, fee, 0, time.Time{}, c.chainManager.addr)

		require.True(t, c.checkTx(tx).IsOK())

		c.nextBlock()
		res := c.recheckTx(tx)
		require.True(t, res.IsOK(), res.Log)

		c.nextBlock()
		res = c.recheckTx(tx)
		assertABCIError(t, feegrant.ErrFeeLimitExpired, res.Codespace, res.Code, res.Log)
	})

	t.Run("a fee grant whose spend limit equals the fee is not used up by the margin check", func(t *testing.T) {
		c := newTestChain(t)
		c.grantFeeAllowance(c.chainManager, c.user, time.Time{}, fee)
		granterBalance := c.balanceOf(c.chainManager.addr, feeDenom)
		tx := c.txWithTimeout(c.user, fee, 0, time.Time{}, c.chainManager.addr)

		res := c.checkTx(tx)
		require.True(t, res.IsOK(), res.Log)

		results := c.nextBlock(tx)
		require.Len(t, results, 1)
		assert.True(t, results[0].IsOK(), results[0].Log)
		assert.Equal(t, granterBalance.Sub(fee.AmountOf(feeDenom)), c.balanceOf(c.chainManager.addr, feeDenom))
	})

	t.Run("block execution is not affected", func(t *testing.T) {
		c := newTestChain(t)
		tx := c.txWithTimeout(c.user, fee, 0, c.time.Add(authante.CheckTxExpiryMargin-time.Nanosecond), nil)

		results := c.nextBlock(tx)
		require.Len(t, results, 1)
		assert.True(t, results[0].IsOK(), results[0].Log)
	})
}

// grantFeeAllowance lets the granter pay the grantee's fees up to the spend limit (none if nil) until the expiration
// (none if zero), in its own block
func (c *testChain) grantFeeAllowance(granter, grantee *testAccount, expiration time.Time, spendLimit sdk.Coins) {
	allowance := &feegrant.BasicAllowance{SpendLimit: spendLimit}
	if !expiration.IsZero() {
		allowance.Expiration = &expiration
	}

	msg := funcs.Must(feegrant.NewMsgGrantAllowance(allowance, granter.addr, grantee.addr))
	results := c.nextBlock(c.tx(granter, msg))
	require.True(c.t, results[len(results)-1].IsOK(), results[len(results)-1].Log)
}

// assertABCIError checks that an ABCI response carries the given error, by codespace as well as code
func assertABCIError(t *testing.T, expected *errorsmod.Error, codespace string, code uint32, log string) {
	t.Helper()
	assert.Equal(t, expected.Codespace(), codespace, log)
	assert.Equal(t, expected.ABCICode(), code, log)
}
