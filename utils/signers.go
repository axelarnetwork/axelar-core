package utils

import (
	"bytes"

	errorsmod "cosmossdk.io/errors"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

func RequireSameSigner(cdc codec.Codec, wrapper sdk.Msg, inners []sdk.Msg) error {
	wrapperSigners, _, err := cdc.GetMsgV1Signers(wrapper)
	if err != nil {
		return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
	}

	for _, inner := range inners {
		innerSigners, _, err := cdc.GetMsgV1Signers(inner)
		if err != nil {
			return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, err.Error())
		}

		if len(innerSigners) != len(wrapperSigners) {
			return errorsmod.Wrap(sdkerrors.ErrInvalidRequest, "invalid number of signers for inner message")
		}

		if !equalSigners(wrapperSigners, innerSigners) {
			return errorsmod.Wrap(sdkerrors.ErrUnauthorized, "signers mismatch")
		}
	}

	return nil
}

func equalSigners(first, second [][]byte) bool {
	if len(first) != len(second) {
		return false
	}

	for i := range first {
		if !bytes.Equal(first[i], second[i]) {
			return false
		}
	}

	return true
}
