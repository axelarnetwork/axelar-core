package types

import (
	"errors"

	errorsmod "cosmossdk.io/errors"
	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	"github.com/axelarnetwork/utils/slices"
)

const TxLimit = 10

// ConfirmGatewayTxGasCost is charged for every tx ID in a ConfirmGatewayTxs request.
const ConfirmGatewayTxGasCost = storetypes.Gas(25_000_000)

// NewConfirmGatewayTxsRequest creates a message of type ConfirmGatewayTxsRequest
func NewConfirmGatewayTxsRequest(sender sdk.AccAddress, chain nexus.ChainName, txIDs []Hash) *ConfirmGatewayTxsRequest {
	return &ConfirmGatewayTxsRequest{
		Sender: sender.String(),
		Chain:  chain,
		TxIDs:  txIDs,
	}
}

// Route implements sdk.Msg
func (m ConfirmGatewayTxsRequest) Route() string {
	return RouterKey
}

// Type implements sdk.Msg
func (m ConfirmGatewayTxsRequest) Type() string {
	return "ConfirmGatewayTxs"
}

// ValidateBasic implements sdk.Msg
func (m ConfirmGatewayTxsRequest) ValidateBasic() error {
	if _, err := sdk.AccAddressFromBech32(m.Sender); err != nil {
		return errorsmod.Wrap(sdkerrors.ErrInvalidAddress, errorsmod.Wrap(err, "sender").Error())
	}

	if err := m.Chain.Validate(); err != nil {
		return errorsmod.Wrap(err, "invalid chain")
	}

	if len(m.TxIDs) == 0 {
		return errors.New("tx ids cannot be empty")
	}

	if len(m.TxIDs) > TxLimit {
		return errors.New("tx ids limit exceeded")
	}

	if slices.Any(m.TxIDs, Hash.IsZero) {
		return errors.New("invalid tx id")
	}

	if slices.HasDuplicates(m.TxIDs) {
		return errors.New("duplicate tx ids")
	}

	return nil
}

// GetSignBytes implements sdk.Msg
func (m ConfirmGatewayTxsRequest) GetSignBytes() []byte {
	bz := ModuleCdc.MustMarshalJSON(&m)
	return sdk.MustSortJSON(bz)
}
