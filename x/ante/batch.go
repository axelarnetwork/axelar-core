package ante

import (
	"slices"

	errorsmod "cosmossdk.io/errors"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/authz"

	"github.com/axelarnetwork/axelar-core/utils"
	auxiliarytypes "github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	evmtypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	multisigtypes "github.com/axelarnetwork/axelar-core/x/multisig/types"
	permission "github.com/axelarnetwork/axelar-core/x/permission/exported"
	rewardtypes "github.com/axelarnetwork/axelar-core/x/reward/types"
)

// txWithUnwrappedMsgs implements the FeeTx interface
type txWithUnwrappedMsgs struct {
	sdk.FeeTx
	messages []sdk.Msg
}

func newTxWithUnwrappedMsgs(tx sdk.Tx) (txWithUnwrappedMsgs, error) {
	feeTx, ok := tx.(sdk.FeeTx)
	if !ok {
		return txWithUnwrappedMsgs{}, errorsmod.Wrap(sdkerrors.ErrTxDecode, "tx must be a FeeTx")
	}

	unpacked, err := UnwrapMsgs(tx.GetMsgs())
	if err != nil {
		return txWithUnwrappedMsgs{}, err
	}

	return txWithUnwrappedMsgs{feeTx, unpacked}, nil
}

func (t txWithUnwrappedMsgs) GetMsgs() []sdk.Msg {
	return t.messages
}

// BatchDecorator unwraps batch requests and passes them to the next AnteHandler
type BatchDecorator struct {
	cdc codec.Codec
}

// NewBatchDecorator is the constructor for BatchDecorator
func NewBatchDecorator(cdc codec.Codec) BatchDecorator {
	return BatchDecorator{
		cdc,
	}
}

// AnteHandle unwraps batch requests and passes them to the next AnteHandler
func (b BatchDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	// Shape checks and inner-signer binding are bytes-only, so skip them on recheck.
	if !ctx.IsReCheckTx() {
		if err := ValidateWrappedMsgs(tx.GetMsgs()); err != nil {
			return ctx, err
		}
		if err := ValidateWrappedMsgSigners(b.cdc, tx.GetMsgs()); err != nil {
			return ctx, err
		}
	}

	tx, err := newTxWithUnwrappedMsgs(tx)
	if err != nil {
		return ctx, err
	}

	return next(ctx, tx, simulate)
}

func UnwrapMsgs(msgs []sdk.Msg) ([]sdk.Msg, error) {
	var unpackedMsgs []sdk.Msg

	for _, msg := range msgs {
		unpackedMsgs = append(unpackedMsgs, msg)

		switch m := msg.(type) {
		case *auxiliarytypes.BatchRequest:
			inner, err := UnwrapMsgs(m.UnwrapMessages())
			if err != nil {
				return nil, err
			}
			unpackedMsgs = append(unpackedMsgs, inner...)
		case *authz.MsgExec:
			innerMsgs, err := m.GetMessages()
			if err != nil {
				return nil, errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
			}
			unpackedMsgs = append(unpackedMsgs, innerMsgs...)
		case *rewardtypes.RefundMsgRequest:
			if m.InnerMessage == nil {
				continue
			}
			if inner := m.GetInnerMessage(); inner != nil {
				unpackedMsgs = append(unpackedMsgs, inner)
			}
		}
	}

	return unpackedMsgs, nil
}

// ValidateWrappedMsgs bounds how deep messages may be wrapped. A message may be wrapped at most one
// level, except RefundMsgRequest.
func ValidateWrappedMsgs(msgs []sdk.Msg) error {
	for _, msg := range msgs {
		switch m := msg.(type) {
		case *authz.MsgExec:
			innerMsgs, err := m.GetMessages()
			if err != nil {
				return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
			}
			gated, err := containsRoleGatedMsg(innerMsgs)
			if err != nil {
				return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
			}
			if gated {
				return errorsmod.Wrap(sdkerrors.ErrUnauthorized, "authz MsgExec must not wrap role-restricted messages")
			}
			if containsWrapperMsg(innerMsgs) {
				return errorsmod.Wrap(sdkerrors.ErrUnauthorized, "authz MsgExec must not wrap a MsgExec, BatchRequest, or RefundMsgRequest")
			}
		case *auxiliarytypes.BatchRequest:
			for _, inner := range m.UnwrapMessages() {
				switch inner := inner.(type) {
				case *authz.MsgExec:
					return errorsmod.Wrap(sdkerrors.ErrUnauthorized, "BatchRequest must not wrap an authz MsgExec")
				case *auxiliarytypes.BatchRequest:
					return errorsmod.Wrap(sdkerrors.ErrUnauthorized, "BatchRequest must not wrap another BatchRequest")
				case *rewardtypes.RefundMsgRequest:
					if err := validateRefundInner(inner); err != nil {
						return err
					}
				}
			}
		case *rewardtypes.RefundMsgRequest:
			if err := validateRefundInner(m); err != nil {
				return err
			}
		}
	}

	return nil
}

// validateRefundInner rejects a RefundMsgRequest that wraps another wrapper; its inner must be a leaf.
func validateRefundInner(m *rewardtypes.RefundMsgRequest) error {
	if m.InnerMessage == nil {
		return nil
	}

	inner := m.GetInnerMessage()
	if inner == nil {
		return nil
	}

	if containsWrapperMsg([]sdk.Msg{inner}) {
		return errorsmod.Wrap(sdkerrors.ErrUnauthorized, "RefundMsgRequest must not wrap a MsgExec, BatchRequest, or RefundMsgRequest")
	}

	return nil
}

// ValidateWrappedMsgSigners checks the signers of messages wrapped in a BatchRequest, a
// RefundMsgRequest, or an authz MsgExec. A BatchRequest or RefundMsgRequest must declare the same
// signer as every message it wraps. A MsgExec is not bound to its grantee (authz lets a grantee act
// for a granter), so its inner signers are only required to be extractable, not to match.
func ValidateWrappedMsgSigners(cdc codec.Codec, msgs []sdk.Msg) error {
	for _, msg := range msgs {
		switch m := msg.(type) {
		case *auxiliarytypes.BatchRequest:
			inners := m.UnwrapMessages()
			if err := utils.RequireSameSigner(cdc, m, inners); err != nil {
				return err
			}
			if err := ValidateWrappedMsgSigners(cdc, inners); err != nil {
				return err
			}
		case *rewardtypes.RefundMsgRequest:
			if m.InnerMessage == nil {
				continue
			}
			if inner := m.GetInnerMessage(); inner != nil {
				if err := utils.RequireSameSigner(cdc, m, []sdk.Msg{inner}); err != nil {
					return err
				}
				if err := ValidateWrappedMsgSigners(cdc, []sdk.Msg{inner}); err != nil {
					return err
				}
			}
		case *authz.MsgExec:
			inners, err := m.GetMessages()
			if err != nil {
				return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
			}
			for _, inner := range inners {
				if _, _, err := cdc.GetMsgV1Signers(inner); err != nil {
					return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
				}
			}
		}
	}

	return nil
}

// authzExecutableRoleGatedMsgs lists the role-gated messages a role holder may delegate through
// authz.
var authzExecutableRoleGatedMsgs = []string{
	sdk.MsgTypeURL(&multisigtypes.StartKeygenRequest{}),
	sdk.MsgTypeURL(&evmtypes.CreateTransferOperatorshipRequest{}),
}

func containsRoleGatedMsg(msgs []sdk.Msg) (bool, error) {
	for _, msg := range msgs {
		role, err := permissionRole(msg)
		if err != nil {
			return false, err
		}

		if slices.Contains(authzExecutableRoleGatedMsgs, sdk.MsgTypeURL(msg)) {
			continue
		}

		if role != permission.ROLE_UNSPECIFIED && role != permission.ROLE_UNRESTRICTED {
			return true, nil
		}
	}

	return false, nil
}

func containsWrapperMsg(msgs []sdk.Msg) bool {
	for _, msg := range msgs {
		switch msg.(type) {
		case *authz.MsgExec, *auxiliarytypes.BatchRequest, *rewardtypes.RefundMsgRequest:
			return true
		}
	}

	return false
}
