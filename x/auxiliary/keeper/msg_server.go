package keeper

import (
	"context"
	"fmt"

	errorsmod "cosmossdk.io/errors"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/axelarnetwork/axelar-core/utils"
	"github.com/axelarnetwork/axelar-core/utils/events"
	"github.com/axelarnetwork/axelar-core/x/auxiliary/types"
)

var _ types.MsgServiceServer = msgServer{}

type msgServer struct {
	router        *baseapp.MsgServiceRouter
	cdc           codec.Codec
	upgradeKeeper utils.Release162UpgradeKeeper
}

// NewMsgServer returns the auxiliary msg server. upgradeKeeper is used to decide whether batch responses leave out node-dependent
// content (see Batch).
func NewMsgServer(msgServiceRouter *baseapp.MsgServiceRouter, cdc codec.Codec, upgradeKeeper utils.Release162UpgradeKeeper) types.MsgServiceServer {
	return msgServer{
		router:        msgServiceRouter,
		cdc:           cdc,
		upgradeKeeper: upgradeKeeper,
	}
}

func (s msgServer) Batch(c context.Context, req *types.BatchRequest) (*types.BatchResponse, error) {
	ctx := sdk.UnwrapSDKContext(c)

	messages := req.UnwrapMessages()

	if err := utils.RequireSameSigner(s.cdc, req, messages); err != nil {
		return nil, err
	}

	release162Enabled := utils.Release162Enabled(ctx, s.upgradeKeeper)

	var results []types.BatchResponse_Response

	for i, message := range messages {
		var batchResponse types.BatchResponse_Response

		cacheCtx, writeCache := ctx.CacheContext()
		res, err := s.processMessage(cacheCtx, message, release162Enabled)
		if err != nil {
			errResponse := err.Error()
			if release162Enabled {
				errResponse = utils.ABCIErrorString(err)
			}
			batchResponse = types.BatchResponse_Response{Res: &types.BatchResponse_Response_Err{Err: errResponse}}

			events.Emit(ctx, &types.BatchedMessageFailed{
				Index: int32(i),
				Error: err.Error(),
			})
		} else {
			result := res
			if release162Enabled {
				result = &sdk.Result{Data: res.Data, MsgResponses: res.MsgResponses}
			}
			batchResponse = types.BatchResponse_Response{Res: &types.BatchResponse_Response_Result{Result: result}}

			writeCache()
			ctx.EventManager().EmitEvents(res.GetEvents())
		}

		results = append(results, batchResponse)
	}

	return &types.BatchResponse{
		Responses: results,
	}, nil
}

func (s msgServer) processMessage(ctx sdk.Context, message sdk.Msg, release162Enabled bool) (*sdk.Result, error) {
	handler := s.router.Handler(message)
	if handler == nil {
		if !release162Enabled {
			return nil, fmt.Errorf("unrecognized message type: %s", sdk.MsgTypeURL(message))
		}
		return nil, errorsmod.Wrapf(sdkerrors.ErrUnknownRequest, "unrecognized message type: %s", sdk.MsgTypeURL(message))
	}

	res, err := handler(ctx, message)
	if err != nil {
		return nil, errorsmod.Wrap(err, "execution failed")
	}

	return res, nil
}
