package params

import (
	errorsmod "cosmossdk.io/errors"
	"github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"google.golang.org/protobuf/encoding/protowire"
)

// TxRaw field numbers.
const (
	txRawBodyBytes     protowire.Number = 1
	txRawAuthInfoBytes protowire.Number = 2
	txRawSignatures    protowire.Number = 3
)

type txConfigWrapper struct {
	client.TxConfig
}

// TxDecoder returns the wrapped decoder, guarded by rejectDuplicateTxRawFields.
func (c txConfigWrapper) TxDecoder() sdk.TxDecoder {
	inner := c.TxConfig.TxDecoder()

	return func(txBytes []byte) (sdk.Tx, error) {
		if err := rejectDuplicateTxRawFields(txBytes); err != nil {
			return nil, err
		}

		return inner(txBytes)
	}
}

// rejectDuplicateTxRawFields rejects TxRaw encodings that repeat body_bytes or
// auth_info_bytes.
func rejectDuplicateTxRawFields(txBytes []byte) error {
	var seenBody, seenAuthInfo bool

	for len(txBytes) > 0 {
		num, typ, n := protowire.ConsumeTag(txBytes)
		if n < 0 {
			return errorsmod.Wrap(sdkerrors.ErrTxDecode, protowire.ParseError(n).Error())
		}
		if n != protowire.SizeTag(num) {
			return errorsmod.Wrapf(sdkerrors.ErrTxDecode,
				"tag varint for TxRaw field %d is not as short as possible, read %d, only need %d",
				num, n, protowire.SizeTag(num))
		}
		txBytes = txBytes[n:]

		switch num {
		case txRawBodyBytes:
			if seenBody {
				return errorsmod.Wrap(sdkerrors.ErrTxDecode, "duplicate TxRaw field body_bytes")
			}
			seenBody = true
		case txRawAuthInfoBytes:
			if seenAuthInfo {
				return errorsmod.Wrap(sdkerrors.ErrTxDecode, "duplicate TxRaw field auth_info_bytes")
			}
			seenAuthInfo = true
		case txRawSignatures:
			// repeated field, duplicates are part of a well-formed encoding
		default:
			return errorsmod.Wrapf(sdkerrors.ErrTxDecode, "unknown TxRaw field %d", num)
		}

		if n = protowire.ConsumeFieldValue(num, typ, txBytes); n < 0 {
			return errorsmod.Wrap(sdkerrors.ErrTxDecode, protowire.ParseError(n).Error())
		}
		txBytes = txBytes[n:]
	}

	return nil
}
