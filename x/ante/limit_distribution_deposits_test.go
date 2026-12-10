package ante_test

import (
	"testing"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/testutils/rand"
	"github.com/axelarnetwork/axelar-core/x/ante"
	"github.com/axelarnetwork/axelar-core/x/ante/types/mock"
	. "github.com/axelarnetwork/utils/test"
)

func TestLimitDistributionDeposits(t *testing.T) {
	var (
		handler   sdk.AnteDecorator
		msg       sdk.Msg
		feePolicy *mock.FeePolicyMock
	)

	runTx := func() error {
		tx := &mock.TxMock{
			GetMsgsFunc: func() []sdk.Msg { return []sdk.Msg{msg} },
		}

		_, err := handler.AnteHandle(sdk.Context{}, tx, false,
			func(sdk.Context, sdk.Tx, bool) (sdk.Context, error) { return sdk.Context{}, nil })

		return err
	}

	letTxThrough := func(t *testing.T) { assert.NoError(t, runTx()) }
	stopTx := func(t *testing.T) { assert.Error(t, runTx()) }

	depositToValidator := func(amount sdk.Coins) func() {
		return func() {
			msg = &distrtypes.MsgDepositValidatorRewardsPool{
				Depositor:        rand.AccAddr().String(),
				ValidatorAddress: rand.ValAddr().String(),
				Amount:           amount,
			}
		}
	}

	fundCommunityPool := func(amount sdk.Coins) func() {
		return func() {
			msg = &distrtypes.MsgFundCommunityPool{
				Depositor: rand.AccAddr().String(),
				Amount:    amount,
			}
		}
	}

	var (
		allowed    = sdk.NewCoins(sdk.NewInt64Coin("uaxl", 1000))
		allAllowed = sdk.NewCoins(sdk.NewInt64Coin("uaxl", 1000), sdk.NewInt64Coin("uusdc", 1000))
		disallowed = sdk.NewCoins(sdk.NewInt64Coin("ibc/0123456789ABCDEF", 1))
		mixed      = sdk.NewCoins(sdk.NewInt64Coin("uaxl", 1000), sdk.NewInt64Coin("ibc/0123456789ABCDEF", 1))
		duplicated = sdk.Coins{sdk.NewInt64Coin("uaxl", 1), sdk.NewInt64Coin("uaxl", 1)}
		malformed  = sdk.Coins{sdk.Coin{Denom: "!!!", Amount: math.NewInt(1)}}
	)

	givenLimitDistributionDepositsAnteHandler := Given("the limit distribution deposits ante handler", func() {
		feePolicy = &mock.FeePolicyMock{
			GetAllowedFeeDenomsFunc: func(sdk.Context) []string { return []string{"uaxl", "uusdc"} },
		}
		handler = ante.NewAnteHandlerDecorator(
			ante.ChainMessageAnteDecorators(ante.NewLimitDistributionDeposits(feePolicy)).ToAnteHandler())
	})

	for _, deposit := range []struct {
		name string
		msg  func(sdk.Coins) func()
	}{
		{"a deposit into a validator rewards pool", depositToValidator},
		{"community pool funding", fundCommunityPool},
	} {
		givenLimitDistributionDepositsAnteHandler.
			When(deposit.name+" uses an allowed denom", deposit.msg(allowed)).
			Then("should go through", letTxThrough).
			Run(t)

		givenLimitDistributionDepositsAnteHandler.
			When(deposit.name+" uses every allowed denom", deposit.msg(allAllowed)).
			Then("should go through", letTxThrough).
			Run(t)

		givenLimitDistributionDepositsAnteHandler.
			When(deposit.name+" uses a denom that cannot pay fees", deposit.msg(disallowed)).
			Then("should return an error", stopTx).
			Run(t)

		givenLimitDistributionDepositsAnteHandler.
			When(deposit.name+" mixes an allowed denom with a disallowed one", deposit.msg(mixed)).
			Then("should return an error", stopTx).
			Run(t)

		givenLimitDistributionDepositsAnteHandler.
			When(deposit.name+" carries duplicated denoms", deposit.msg(duplicated)).
			Then("should return an error", stopTx).
			Run(t)

		givenLimitDistributionDepositsAnteHandler.
			When(deposit.name+" carries a malformed denom", deposit.msg(malformed)).
			Then("should return an error", stopTx).
			Run(t)
	}

	givenLimitDistributionDepositsAnteHandler.
		When("the allowlist is empty", func() {
			feePolicy.GetAllowedFeeDenomsFunc = func(sdk.Context) []string { return nil }
			msg = &distrtypes.MsgFundCommunityPool{
				Depositor: rand.AccAddr().String(),
				Amount:    allowed,
			}
		}).
		Then("should return an error", stopTx).
		Run(t)

	givenLimitDistributionDepositsAnteHandler.
		When("the message is unrelated to distribution", func() {
			msg = &distrtypes.MsgWithdrawDelegatorReward{
				DelegatorAddress: rand.AccAddr().String(),
				ValidatorAddress: rand.ValAddr().String(),
			}
		}).
		Then("should go through", letTxThrough).
		Run(t)
}
