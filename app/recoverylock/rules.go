package recoverylock

import (
	"bytes"
	"fmt"

	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// checkRule runs only for a listed signer. The codec derives signer bytes from
// the same fields used to authenticate the transaction, including validator
// operator addresses for commission withdrawals. Every message type that is
// not listed here is refused, including wrapper messages (authz MsgExec,
// auxiliary BatchRequest, reward RefundMsgRequest) signed by a listed wallet.
func (l *Lock) checkRule(ctx sdk.Context, msg sdk.Msg, signer []byte) error {
	switch m := msg.(type) {
	case *banktypes.MsgSend:
		return l.checkDestination(m.ToAddress, signer, false)
	case *wasmtypes.MsgExecuteContract:
		return l.checkWasmExit(ctx, m, signer)
	case *authz.MsgRevoke:
		return nil
	case *stakingtypes.MsgUndelegate, *distrtypes.MsgWithdrawDelegatorReward, *distrtypes.MsgWithdrawValidatorCommission:
		withdraw, err := l.distr.GetDelegatorWithdrawAddr(ctx, signer)
		if err != nil {
			return err
		}
		if !bytes.Equal(withdraw, signer) && !l.cfg.isRecovery(signer, withdraw) {
			return fmt.Errorf("set the withdraw address to the wallet or its recovery address first")
		}
		return nil
	case *distrtypes.MsgSetWithdrawAddress:
		return l.checkDestination(m.WithdrawAddress, signer, true)
	default:
		return fmt.Errorf("message %s is not allowed for a listed signer", sdk.MsgTypeURL(msg))
	}
}

func (l *Lock) checkDestination(destination string, signer []byte, allowSelf bool) error {
	addr, err := l.addr.StringToBytes(destination)
	if err != nil {
		return err
	}
	if l.cfg.isRecovery(signer, addr) || (allowSelf && bytes.Equal(signer, addr)) {
		return nil
	}
	return fmt.Errorf("destination %s is outside the allowed addresses for this message", destination)
}
