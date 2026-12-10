package keeper

import (
	"context"
	"fmt"

	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/axelarnetwork/axelar-core/utils"
	"github.com/axelarnetwork/axelar-core/utils/events"
	vote "github.com/axelarnetwork/axelar-core/x/vote/exported"
	"github.com/axelarnetwork/axelar-core/x/vote/types"
)

type msgServer struct {
	Keeper
	upgradeKeeper utils.Release162UpgradeKeeper
}

// NewMsgServerImpl returns a new msg server instance. upgradeKeeper is used to decide whether the response to a vote whose
// handler failed leaves out the error text (see Vote).
func NewMsgServerImpl(keeper Keeper, upgradeKeeper utils.Release162UpgradeKeeper) types.MsgServiceServer {
	return msgServer{
		Keeper:        keeper,
		upgradeKeeper: upgradeKeeper,
	}
}

// Vote handles vote request
func (s msgServer) Vote(c context.Context, req *types.VoteRequest) (*types.VoteResponse, error) {
	ctx := sdk.UnwrapSDKContext(c)

	sender, err := sdk.AccAddressFromBech32(req.Sender)
	if err != nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrapf("invalid sender: %s", err)
	}

	voter := s.snapshotter.GetOperator(ctx, sender)
	if voter == nil {
		return nil, fmt.Errorf("account %v is not registered as a validator proxy", req.Sender)
	}

	poll, ok := s.GetPoll(ctx, req.PollID)
	if !ok {
		return nil, fmt.Errorf("poll %s not found", req.PollID)
	}

	voteResult, err := poll.Vote(voter, ctx.BlockHeight(), req.Vote.GetCachedValue().(codec.ProtoMarshaler))
	if err != nil {
		return nil, err
	}

	if voteResult != vote.NoVote {
		events.Emit(ctx,
			&types.Voted{
				Module: types.ModuleName,
				Action: types.AttributeValueVote,
				Poll:   req.PollID.String(),
				Voter:  req.Sender,
				State:  poll.GetState().String(),
			})
	}

	switch poll.GetState() {
	case vote.Pending:
		return &types.VoteResponse{Log: fmt.Sprintf("not enough votes to confirm poll %s yet", req.PollID.String())}, nil
	case vote.Failed:
		return &types.VoteResponse{Log: fmt.Sprintf("poll %s failed", req.PollID.String())}, nil
	case vote.Completed:
		if voteResult == vote.VoteInTime {
			voteHandler := s.GetVoteRouter().GetHandler(poll.GetModule())
			if err := voteHandler.HandleResult(ctx, poll); err != nil {
				if !utils.Release162Enabled(ctx, s.upgradeKeeper) {
					return &types.VoteResponse{Log: fmt.Sprintf("vote handler failed %s", err.Error())}, nil
				}

				events.Emit(ctx, &types.VoteHandlerFailed{
					Module: poll.GetModule(),
					Poll:   req.PollID.String(),
					Error:  err.Error(),
				})

				return &types.VoteResponse{Log: fmt.Sprintf("vote handler failed: %s", utils.ABCIErrorString(err))}, nil
			}
		}

		return &types.VoteResponse{}, nil
	default:
		panic(fmt.Sprintf("unexpected poll state %s", poll.GetState().String()))
	}
}

func (s msgServer) UpdateParams(c context.Context, req *types.UpdateParamsRequest) (*types.UpdateParamsResponse, error) {
	ctx := sdk.UnwrapSDKContext(c)

	if err := req.Params.Validate(); err != nil {
		return nil, sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}

	s.SetParams(ctx, req.Params)
	return &types.UpdateParamsResponse{}, nil
}
