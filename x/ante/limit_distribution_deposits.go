package ante

import (
	"slices"

	errorsmod "cosmossdk.io/errors"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"

	"github.com/axelarnetwork/axelar-core/x/ante/types"
)

// LimitDistributionDeposits restricts the two x/distribution messages that let any account write a
// caller-supplied set of denominations into the module's accumulators.
type LimitDistributionDeposits struct {
	feePolicy types.FeePolicy
}

// NewLimitDistributionDeposits constructor for LimitDistributionDeposits
func NewLimitDistributionDeposits(feePolicy types.FeePolicy) LimitDistributionDeposits {
	return LimitDistributionDeposits{feePolicy: feePolicy}
}

// AnteHandle fails the transaction if a deposit into the distribution accumulators carries invalid
// coins, or a denomination that is not allowed to pay fees
func (d LimitDistributionDeposits) AnteHandle(ctx sdk.Context, msgs []sdk.Msg, simulate bool, next MessageAnteHandler) (sdk.Context, error) {
	for _, msg := range msgs {
		var amount sdk.Coins

		switch msg := msg.(type) {
		case *distrtypes.MsgDepositValidatorRewardsPool:
			amount = msg.Amount
		case *distrtypes.MsgFundCommunityPool:
			amount = msg.Amount
		default:
			continue
		}

		if err := d.checkDepositDenoms(ctx, amount); err != nil {
			return ctx, err
		}
	}

	return next(ctx, msgs, simulate)
}

func (d LimitDistributionDeposits) checkDepositDenoms(ctx sdk.Context, amount sdk.Coins) error {
	if err := amount.Validate(); err != nil {
		return errorsmod.Wrap(sdkerrors.ErrInvalidCoins, err.Error())
	}

	allowed := d.feePolicy.GetAllowedFeeDenoms(ctx)

	for _, coin := range amount {
		if !slices.Contains(allowed, coin.Denom) {
			return errorsmod.Wrapf(sdkerrors.ErrInvalidCoins,
				"the distribution module cannot accept a deposit in denomination %q", coin.Denom)
		}
	}

	return nil
}
