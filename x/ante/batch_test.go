package ante_test

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/authz"
	"github.com/stretchr/testify/assert"

	appParams "github.com/axelarnetwork/axelar-core/app/params"
	"github.com/axelarnetwork/axelar-core/testutils/rand"
	"github.com/axelarnetwork/axelar-core/x/ante"
	"github.com/axelarnetwork/axelar-core/x/ante/types/mock"
	auxiliarytypes "github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	evmTypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	rewardtypes "github.com/axelarnetwork/axelar-core/x/reward/types"
	vote "github.com/axelarnetwork/axelar-core/x/vote/exported"
	votetypes "github.com/axelarnetwork/axelar-core/x/vote/types"
	. "github.com/axelarnetwork/utils/test"
)

func TestBatch(t *testing.T) {
	var (
		handler       sdk.AnteDecorator
		tx            *mock.FeeTxMock
		batchMsg      *auxiliarytypes.BatchRequest
		unwrappedMsgs []sdk.Msg
	)

	sender := rand.AccAddr()

	givenBatchAnteHandler := Given("the batch ante handler", func() {
		encCfg := appParams.MakeEncodingConfig()
		handler = ante.NewBatchDecorator(encCfg.Codec)
	})

	givenBatchAnteHandler.
		When("messages do not contain batch", func() {
			tx = &mock.FeeTxMock{
				GetMsgsFunc: func() []sdk.Msg {
					return []sdk.Msg{
						votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
						votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
						votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
					}
				},
			}
		}).
		Then("should pass messages as it", func(t *testing.T) {
			_, err := handler.AnteHandle(sdk.Context{}, tx, false,
				func(_ sdk.Context, tx sdk.Tx, _ bool) (sdk.Context, error) {
					unwrappedMsgs = tx.GetMsgs()
					return sdk.Context{}, nil
				})

			assert.NoError(t, err)
			assert.Equal(t, 3, len(unwrappedMsgs))
		}).
		Run(t)

	givenBatchAnteHandler.
		When("a Batch Request is valid", func() {
			batchMsg = auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{
				votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
				votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
			})
		}).
		Then("should unwrap inner message", func(t *testing.T) {
			tx = &mock.FeeTxMock{
				GetMsgsFunc: func() []sdk.Msg {
					return []sdk.Msg{
						votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
						batchMsg,
						votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
						batchMsg,
						votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
					}
				},
			}

			_, err := handler.AnteHandle(sdk.Context{}, tx, false,
				func(_ sdk.Context, tx sdk.Tx, _ bool) (sdk.Context, error) {
					unwrappedMsgs = tx.GetMsgs()
					return sdk.Context{}, nil
				})

			assert.NoError(t, err)
			assert.Equal(t, 9, len(unwrappedMsgs))
		}).
		Run(t)

	givenBatchAnteHandler.
		When("a tx contains an authz MsgExec wrapping messages", func() {
			exec := authz.NewMsgExec(sender, []sdk.Msg{
				votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
			})
			tx = &mock.FeeTxMock{
				GetMsgsFunc: func() []sdk.Msg {
					return []sdk.Msg{&exec}
				},
			}
		}).
		Then("should unwrap the inner messages", func(t *testing.T) {
			_, err := handler.AnteHandle(sdk.Context{}, tx, false,
				func(_ sdk.Context, tx sdk.Tx, _ bool) (sdk.Context, error) {
					unwrappedMsgs = tx.GetMsgs()
					return sdk.Context{}, nil
				})

			assert.NoError(t, err)
			assert.Equal(t, 2, len(unwrappedMsgs))
		}).
		Run(t)

	givenBatchAnteHandler.
		When("a tx contains a RefundMsgRequest", func() {
			tx = &mock.FeeTxMock{
				GetMsgsFunc: func() []sdk.Msg {
					return []sdk.Msg{
						rewardtypes.NewRefundMsgRequest(sender, votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3))))),
					}
				},
			}
		}).
		Then("should unwrap the refund inner message", func(t *testing.T) {
			_, err := handler.AnteHandle(sdk.Context{}, tx, false,
				func(_ sdk.Context, tx sdk.Tx, _ bool) (sdk.Context, error) {
					unwrappedMsgs = tx.GetMsgs()
					return sdk.Context{}, nil
				})

			assert.NoError(t, err)
			assert.Equal(t, 2, len(unwrappedMsgs))
		}).
		Run(t)
}

func TestBatchInnerSignerBinding(t *testing.T) {
	encCfg := appParams.MakeEncodingConfig()
	handler := ante.NewBatchDecorator(encCfg.Codec)

	wrapperSigner := rand.AccAddr()
	otherSigner := rand.AccAddr()

	run := func(ctx sdk.Context, msgs ...sdk.Msg) error {
		tx := &mock.FeeTxMock{GetMsgsFunc: func() []sdk.Msg { return msgs }}
		_, err := handler.AnteHandle(ctx, tx, false,
			func(sdk.Context, sdk.Tx, bool) (sdk.Context, error) { return sdk.Context{}, nil })
		return err
	}

	voteOf := func(signer sdk.AccAddress) sdk.Msg {
		return votetypes.NewVoteRequest(signer, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3))))
	}

	checkTx := sdk.Context{}
	reCheckTx := sdk.Context{}.WithIsReCheckTx(true)

	// wrappers whose inner message declares a different signer than the wrapper
	batchMismatch := auxiliarytypes.NewBatchRequest(wrapperSigner, []sdk.Msg{&evmTypes.CreateDeployTokenRequest{Sender: otherSigner.String()}})
	refundMismatch := rewardtypes.NewRefundMsgRequest(wrapperSigner, &evmTypes.CreateDeployTokenRequest{Sender: otherSigner.String()})
	nestedMismatch := auxiliarytypes.NewBatchRequest(wrapperSigner, []sdk.Msg{
		rewardtypes.NewRefundMsgRequest(wrapperSigner, &evmTypes.CreateDeployTokenRequest{Sender: otherSigner.String()}),
	})

	// an inner signer that differs from the wrapper's is rejected on CheckTx, at every nesting level
	assert.ErrorIs(t, run(checkTx, batchMismatch), sdkerrors.ErrUnauthorized)
	assert.ErrorIs(t, run(checkTx, refundMismatch), sdkerrors.ErrUnauthorized)
	assert.ErrorIs(t, run(checkTx, nestedMismatch), sdkerrors.ErrUnauthorized)

	// the binding depends only on tx bytes, so it is skipped on recheck: the decorator
	// passes (state-dependent checks still run later in the ante chain)
	assert.NoError(t, run(reCheckTx, batchMismatch))
	assert.NoError(t, run(reCheckTx, refundMismatch))
	assert.NoError(t, run(reCheckTx, nestedMismatch))

	// when every inner signer equals the wrapper's signer, the wrapper passes on CheckTx
	assert.NoError(t, run(checkTx, auxiliarytypes.NewBatchRequest(wrapperSigner, []sdk.Msg{voteOf(wrapperSigner)})))
	assert.NoError(t, run(checkTx, rewardtypes.NewRefundMsgRequest(wrapperSigner, voteOf(wrapperSigner))))
	assert.NoError(t, run(checkTx, auxiliarytypes.NewBatchRequest(wrapperSigner, []sdk.Msg{rewardtypes.NewRefundMsgRequest(wrapperSigner, voteOf(wrapperSigner))})))
}

// A RefundMsgRequest with no inner message must not panic in the wrapper checks.
func TestWrapperChecksHandleNilRefundInner(t *testing.T) {
	encCfg := appParams.MakeEncodingConfig()
	msgs := []sdk.Msg{&rewardtypes.RefundMsgRequest{Sender: rand.AccAddr().String()}}

	assert.NotPanics(t, func() {
		assert.NoError(t, ante.ValidateWrappedMsgs(msgs))
		assert.NoError(t, ante.ValidateWrappedMsgSigners(encCfg.Codec, msgs))
	})
}

func TestBatchRejectsDisallowedNesting(t *testing.T) {
	encCfg := appParams.MakeEncodingConfig()
	handler := ante.NewBatchDecorator(encCfg.Codec)
	sender := rand.AccAddr()

	voteMsg := votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3))))

	run := func(msgs ...sdk.Msg) error {
		tx := &mock.FeeTxMock{GetMsgsFunc: func() []sdk.Msg { return msgs }}
		_, err := handler.AnteHandle(sdk.Context{}, tx, false,
			func(sdk.Context, sdk.Tx, bool) (sdk.Context, error) { return sdk.Context{}, nil })
		return err
	}

	innerExec := authz.NewMsgExec(sender, []sdk.Msg{voteMsg})
	execInExec := authz.NewMsgExec(sender, []sdk.Msg{&innerExec})
	assert.ErrorIs(t, run(&execInExec), sdkerrors.ErrUnauthorized)

	batchInExec := authz.NewMsgExec(sender, []sdk.Msg{auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{voteMsg})})
	assert.ErrorIs(t, run(&batchInExec), sdkerrors.ErrUnauthorized)

	leafExec := authz.NewMsgExec(sender, []sdk.Msg{voteMsg})
	execInBatch := auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{&leafExec})
	assert.ErrorIs(t, run(execInBatch), sdkerrors.ErrUnauthorized)

	roleGatedInExec := authz.NewMsgExec(sender, []sdk.Msg{&evmTypes.CreateDeployTokenRequest{Sender: sender.String()}})
	assert.ErrorIs(t, run(&roleGatedInExec), sdkerrors.ErrUnauthorized)

	refundInExec := authz.NewMsgExec(sender, []sdk.Msg{rewardtypes.NewRefundMsgRequest(sender, voteMsg)})
	assert.ErrorIs(t, run(&refundInExec), sdkerrors.ErrUnauthorized)

	// a RefundMsgRequest must not wrap another wrapper; its inner must be a leaf
	execInRefund := authz.NewMsgExec(sender, []sdk.Msg{voteMsg})
	assert.ErrorIs(t, run(rewardtypes.NewRefundMsgRequest(sender, &execInRefund)), sdkerrors.ErrUnauthorized)
	assert.ErrorIs(t, run(rewardtypes.NewRefundMsgRequest(sender, auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{voteMsg}))), sdkerrors.ErrUnauthorized)
	assert.ErrorIs(t, run(rewardtypes.NewRefundMsgRequest(sender, rewardtypes.NewRefundMsgRequest(sender, voteMsg))), sdkerrors.ErrUnauthorized)

	// burying the wrapper one refund level below a batch must not evade the rule either
	refundWrappingExec := authz.NewMsgExec(sender, []sdk.Msg{voteMsg})
	batchRefundExec := auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{rewardtypes.NewRefundMsgRequest(sender, &refundWrappingExec)})
	assert.ErrorIs(t, run(batchRefundExec), sdkerrors.ErrUnauthorized)

	// a BatchRequest must not wrap another BatchRequest (no multi-level batching)
	batchInBatch := auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{voteMsg})})
	assert.ErrorIs(t, run(batchInBatch), sdkerrors.ErrUnauthorized)

	// burying a MsgExec one batch level deeper must not evade the no-MsgExec-in-batch rule
	execInInnerBatch := authz.NewMsgExec(sender, []sdk.Msg{voteMsg})
	execInNestedBatch := auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{&execInInnerBatch})})
	assert.ErrorIs(t, run(execInNestedBatch), sdkerrors.ErrUnauthorized)

	flatExec := authz.NewMsgExec(sender, []sdk.Msg{voteMsg})
	assert.NoError(t, run(&flatExec))
	assert.NoError(t, run(auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{voteMsg})))
	// the one permitted two-level shape: batching refunds (BatchRequest -> RefundMsgRequest -> leaf)
	assert.NoError(t, run(auxiliarytypes.NewBatchRequest(sender, []sdk.Msg{rewardtypes.NewRefundMsgRequest(sender, voteMsg)})))

	// shape checks are bytes-only, so they are skipped on recheck (a disallowed shape that
	// passed first CheckTx is not re-rejected while it waits in the mempool)
	runRecheck := func(msgs ...sdk.Msg) error {
		tx := &mock.FeeTxMock{GetMsgsFunc: func() []sdk.Msg { return msgs }}
		_, err := handler.AnteHandle(sdk.Context{}.WithIsReCheckTx(true), tx, false,
			func(sdk.Context, sdk.Tx, bool) (sdk.Context, error) { return sdk.Context{}, nil })
		return err
	}
	assert.NoError(t, runRecheck(batchInBatch))
	assert.NoError(t, runRecheck(execInNestedBatch))
}
