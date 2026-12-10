package recoverylock

import (
	"fmt"

	"cosmossdk.io/core/address"
	errorsmod "cosmossdk.io/errors"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/authz"

	auxiliarytypes "github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	rewardtypes "github.com/axelarnetwork/axelar-core/x/reward/types"
)

// ErrLocked is returned for every refusal by the recovery lock.
var ErrLocked = errorsmod.Register("recoverylock", 1, "recovery lock")

// Lock holds the validated configuration and the keepers the checks need.
type Lock struct {
	cfg        *Config
	cdc        codec.Codec
	addr       address.Codec
	distr      WithdrawAddrKeeper
	querier    ContractReader
	lastHeight func() int64
}

// New returns the lock for cfg, or nil when cfg is nil (disabled
// configuration). The app wires no lock component for a nil Lock.
func New(cfg *Config, cdc codec.Codec, addr address.Codec, distr WithdrawAddrKeeper, lastHeight func() int64) *Lock {
	if cfg == nil {
		return nil
	}
	return &Lock{cfg: cfg, cdc: cdc, addr: addr, distr: distr, lastHeight: lastHeight}
}

// SetWithdrawAddrKeeper sets the distribution keeper. axelar-core creates the
// staking keeper, which receives the lock's staking bank wrapper, before the
// distribution keeper; the app sets the distribution keeper right after it is
// created and before any block runs.
func (l *Lock) SetWithdrawAddrKeeper(distr WithdrawAddrKeeper) {
	l.distr = distr
}

// active uses the block header in consensus and the next height in CheckTx.
// The last committed height is needed when CheckTx has no header after restart.
func (l *Lock) active(ctx sdk.Context) bool {
	return l.inWindow(ctx, l.cfg.activationHeight, l.cfg.expiryTime)
}

func (l *Lock) inWindow(ctx sdk.Context, activationHeight, expiryTime int64) bool {
	if ctx.ChainID() != l.cfg.chainID {
		return false
	}
	height := ctx.BlockHeight()
	if ctx.IsCheckTx() {
		if height == 0 && l.lastHeight != nil {
			height = l.lastHeight()
		}
		height++
		if ctx.BlockTime().IsZero() {
			return height >= activationHeight
		}
	}
	return height >= activationHeight && (expiryTime == 0 || ctx.BlockTime().Unix() < expiryTime)
}

// checkMsg applies the rules to every listed signer of msg and descends into
// the inner messages of the three wrapper types axelar-core routes: authz
// MsgExec, auxiliary BatchRequest and reward RefundMsgRequest. It reports
// whether a listed signer appears at any depth.
func (l *Lock) checkMsg(ctx sdk.Context, msg sdk.Msg, depth int) (bool, error) {
	signers, _, err := l.cdc.GetMsgV1Signers(msg)
	if err != nil {
		return false, sdkerrors.ErrInvalidRequest.Wrap(err.Error())
	}
	involved := false
	for _, signer := range signers {
		if !l.cfg.isListed(signer) {
			continue
		}
		involved = true
		if depth != 0 {
			return true, lockedf("listed accounts require a top-level message")
		}
		if err := l.checkRule(ctx, msg, signer); err != nil {
			return true, ErrLocked.Wrap(err.Error())
		}
	}
	inner, err := innerMessages(msg)
	if err != nil {
		return involved, err
	}
	for _, nested := range inner {
		listed, err := l.checkMsg(ctx, nested, depth+1)
		involved = involved || listed
		if err != nil {
			return involved, err
		}
	}
	return involved, nil
}

// innerMessages returns the messages a wrapper message executes. It does not
// use BatchRequest.UnwrapMessages, which panics on an undecoded entry.
func innerMessages(msg sdk.Msg) ([]sdk.Msg, error) {
	switch m := msg.(type) {
	case *authz.MsgExec:
		inner, err := m.GetMessages()
		if err != nil {
			return nil, sdkerrors.ErrInvalidRequest.Wrap(err.Error())
		}
		return inner, nil
	case *auxiliarytypes.BatchRequest:
		inner := make([]sdk.Msg, 0, len(m.Messages))
		for i := range m.Messages {
			nested, ok := m.Messages[i].GetCachedValue().(sdk.Msg)
			if !ok {
				return nil, sdkerrors.ErrInvalidRequest.Wrapf("batch message %d is not decoded", i)
			}
			inner = append(inner, nested)
		}
		return inner, nil
	case *rewardtypes.RefundMsgRequest:
		if m.InnerMessage == nil {
			return nil, nil
		}
		nested, ok := m.InnerMessage.GetCachedValue().(sdk.Msg)
		if !ok {
			return nil, sdkerrors.ErrInvalidRequest.Wrap("refund inner message is not decoded")
		}
		return []sdk.Msg{nested}, nil
	default:
		return nil, nil
	}
}

func lockedf(format string, args ...any) error {
	return ErrLocked.Wrap(fmt.Sprintf(format, args...))
}
