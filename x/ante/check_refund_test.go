package ante_test

import (
	mathrand "math/rand"
	"os"
	"testing"
	"time"

	"cosmossdk.io/log"
	"github.com/CosmWasm/wasmd/x/wasm"
	abci "github.com/cometbft/cometbft/proto/tendermint/types"
	abcitypes "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	"github.com/cosmos/cosmos-sdk/testutil/testdata"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/version"
	authkeeper "github.com/cosmos/cosmos-sdk/x/auth/keeper"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/app"
	"github.com/axelarnetwork/axelar-core/app/params"
	"github.com/axelarnetwork/axelar-core/testutils/fake"
	"github.com/axelarnetwork/axelar-core/testutils/rand"
	"github.com/axelarnetwork/axelar-core/x/ante"
	"github.com/axelarnetwork/axelar-core/x/ante/types/mock"
	auxiliarytypes "github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	axelarnet "github.com/axelarnetwork/axelar-core/x/axelarnet/types"
	evm "github.com/axelarnetwork/axelar-core/x/evm/types"
	multisig "github.com/axelarnetwork/axelar-core/x/multisig/types"
	"github.com/axelarnetwork/axelar-core/x/nexus/exported"
	nexustypes "github.com/axelarnetwork/axelar-core/x/nexus/types"
	rewardtypes "github.com/axelarnetwork/axelar-core/x/reward/types"
	snapshotkeeper "github.com/axelarnetwork/axelar-core/x/snapshot/keeper"
	snapshottypes "github.com/axelarnetwork/axelar-core/x/snapshot/types"
	votetypes "github.com/axelarnetwork/axelar-core/x/vote/types"
	"github.com/axelarnetwork/utils/funcs"
)

func TestCheckRefundFeeDecorator_AnteHandle(t *testing.T) {
	app.SetConfig()
	app.WasmEnabled = "true"
	app.IBCWasmHooksEnabled = "true"
	version.Version = "0.35.0"
	encConfig := app.MakeEncodingConfig()
	sender := rand.AccAddr()

	testCases := []struct {
		label       string
		succeeds    bool
		refundCount int
		msgs        []sdk.Msg
	}{
		{
			label:       "empty message",
			succeeds:    true,
			refundCount: 0,
			msgs:        []sdk.Msg{},
		},
		{
			label:       "single non-refundable message",
			succeeds:    true,
			refundCount: 0,
			msgs:        []sdk.Msg{&exported.WasmMessage{Sender: sender}},
		},
		{
			label:       "multiple non-refundable messages",
			succeeds:    true,
			refundCount: 0,
			msgs:        []sdk.Msg{&exported.WasmMessage{Sender: sender}, &evm.ConfirmGatewayTxsRequest{Sender: sender.String()}, &axelarnet.LinkRequest{Sender: sender.String()}},
		},
		{
			label:       "single refundable message",
			succeeds:    true,
			refundCount: 1,
			msgs:        []sdk.Msg{rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()})},
		},
		{
			label:       "multiple refundable messages",
			succeeds:    true,
			refundCount: 3,
			msgs: []sdk.Msg{
				rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
				rewardtypes.NewRefundMsgRequest(sender, &multisig.SubmitSignatureRequest{Sender: sender.String()}),
				rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
			},
		},
		{
			label:       "multiple mixed messages",
			succeeds:    false,
			refundCount: 0,
			msgs: []sdk.Msg{
				rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
				rewardtypes.NewRefundMsgRequest(sender, &multisig.SubmitSignatureRequest{Sender: sender.String()}),
				&axelarnet.LinkRequest{Sender: sender.String()},
				rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
			},
		},
		{
			label:       "multiple non-refundable batched messages",
			succeeds:    true,
			refundCount: 0,
			// WasmMessage has no signer, so it can't be batched (it would fail the inner-signer
			// binding here and equalSigners at execution); use signer-bearing non-refundable msgs.
			msgs: []sdk.Msg{auxiliarytypes.NewBatchRequest(
				sender,
				[]sdk.Msg{&evm.ConfirmGatewayTxsRequest{Sender: sender.String()}, &axelarnet.LinkRequest{Sender: sender.String()}},
			)},
		},
		{
			label:       "multiple refundable batched messages",
			succeeds:    true,
			refundCount: 4,
			msgs: []sdk.Msg{auxiliarytypes.NewBatchRequest(
				sender,
				[]sdk.Msg{
					rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
					rewardtypes.NewRefundMsgRequest(sender, &multisig.SubmitSignatureRequest{Sender: sender.String()}),
					rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
					rewardtypes.NewRefundMsgRequest(sender, &multisig.SubmitSignatureRequest{Sender: sender.String()}),
				},
			)},
		},
		{
			label:       "multiple mixed batched messages",
			succeeds:    false,
			refundCount: 0,
			msgs: []sdk.Msg{auxiliarytypes.NewBatchRequest(
				sender,
				[]sdk.Msg{
					rewardtypes.NewRefundMsgRequest(sender, &multisig.SubmitSignatureRequest{Sender: sender.String()}),
					&axelarnet.LinkRequest{Sender: sender.String()},
					rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
				},
			)},
		},
		{
			label:       "non-refundable message and refundable batched messages",
			succeeds:    false,
			refundCount: 0,
			msgs: []sdk.Msg{
				auxiliarytypes.NewBatchRequest(
					sender,
					[]sdk.Msg{
						rewardtypes.NewRefundMsgRequest(sender, &multisig.SubmitSignatureRequest{Sender: sender.String()}),
						rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
					},
				),
				&axelarnet.LinkRequest{Sender: sender.String()},
			},
		},
		{
			label:       "standalone message identical to a refund inner is rejected (skipped by pointer, not value)",
			succeeds:    false,
			refundCount: 0,
			msgs: []sdk.Msg{
				rewardtypes.NewRefundMsgRequest(sender, &votetypes.VoteRequest{Sender: sender.String()}),
				&votetypes.VoteRequest{Sender: sender.String()},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.label, func(t *testing.T) {
			t.Cleanup(func() {
				funcs.MustNoErr(os.RemoveAll("wasm"))
			})

			ctx := prepareCtx(t)
			anteHandler, rewardKeeper := prepareAnteHandler(ctx, sender, encConfig, t)

			// keep track of all the fees to be refunded
			var feeTotal sdk.Coins
			rewardKeeper.SetPendingRefundFunc = func(_ sdk.Context, _ rewardtypes.RefundMsgRequest, refund rewardtypes.Refund) error {
				feeTotal = feeTotal.Add(refund.Fees...)
				return nil
			}

			tx := prepareTx(encConfig, testCase.msgs)
			_, err := anteHandler(ctx, tx, false)

			if testCase.succeeds {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}

			if testCase.refundCount > 0 {
				assert.Len(t, rewardKeeper.SetPendingRefundCalls(), testCase.refundCount)
				assert.Equal(t, tx.GetFee(), feeTotal)
			} else {
				assert.Len(t, rewardKeeper.SetPendingRefundCalls(), 0)
			}
		})
	}
}

func prepareAnteHandler(ctx sdk.Context, sender sdk.AccAddress, encConfig params.EncodingConfig, t log.TestingT) (sdk.AnteHandler, *mock.RewardMock) {
	axelarApp := app.NewAxelarApp(
		log.NewTestLogger(t),
		dbm.NewMemDB(),
		nil,
		true,

		encConfig,
		simtestutil.EmptyAppOptions{},
		[]wasm.Option{},
	)

	// set up proxy and validator because the refund ante handler checks the sender
	bankKeeper := app.GetKeeper[bankkeeper.BaseKeeper](axelarApp.Keepers)
	funcs.MustNoErr(bankKeeper.SetParams(ctx, banktypes.DefaultParams()))
	balance := sdk.NewCoins(sdk.NewInt64Coin("stake", 1e10))
	funcs.MustNoErr(bankKeeper.MintCoins(ctx, nexustypes.ModuleName, balance))
	funcs.MustNoErr(bankKeeper.SendCoinsFromModuleToAccount(ctx, nexustypes.ModuleName, sender, balance))

	stakingKeeper := app.GetKeeper[stakingkeeper.Keeper](axelarApp.Keepers)
	funcs.MustNoErr(stakingKeeper.SetParams(ctx, stakingtypes.DefaultParams()))
	valAddr := rand.ValAddr()
	validator := stakingtypes.Validator{OperatorAddress: valAddr.String()}
	funcs.MustNoErr(stakingKeeper.SetValidator(ctx, validator))

	snapshotKeeper := app.GetKeeper[snapshotkeeper.Keeper](axelarApp.Keepers)
	snapshotKeeper.SetParams(ctx, snapshottypes.DefaultParams())
	funcs.MustNoErr(snapshotKeeper.ActivateProxy(ctx, valAddr, sender))

	rewardKeeper := &mock.RewardMock{}

	anteHandler := ante.NewCheckRefundFeeDecorator(
		encConfig.Codec,
		app.GetKeeper[authkeeper.AccountKeeper](axelarApp.Keepers),
		stakingKeeper,
		snapshotKeeper,
		rewardKeeper,
	)

	// call the batch ante handler first, so we can make sure the refund handler works correctly with batches
	return sdk.ChainAnteDecorators(ante.NewBatchDecorator(encConfig.Codec), anteHandler), rewardKeeper
}

func prepareTx(encConfig params.EncodingConfig, msgs []sdk.Msg) sdk.FeeTx {
	sk, _, _ := testdata.KeyTestPubAddr()

	tx := funcs.Must(simtestutil.GenSignedMockTx(
		mathrand.New(mathrand.NewSource(time.Now().UnixNano())),
		encConfig.TxConfig,
		msgs,
		sdk.NewCoins(sdk.NewInt64Coin("stake", 1000)),
		1000000000,
		"testchain",
		[]uint64{0},
		[]uint64{0},
		sk,
	))
	return tx.(sdk.FeeTx)
}

func prepareCtx(t log.TestingT) sdk.Context {
	return sdk.NewContext(fake.NewMultiStore(), abci.Header{}, false, log.NewTestLogger(t)).
		WithConsensusParams(abcitypes.ConsensusParams{
			Block: &abcitypes.BlockParams{MaxGas: 1000000000},
		})
}
