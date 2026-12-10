package recoverylock

import (
	"context"

	"github.com/cosmos/cosmos-sdk/baseapp"
	sdk "github.com/cosmos/cosmos-sdk/types"
	txtypes "github.com/cosmos/cosmos-sdk/types/tx"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

// SendRestriction returns the coin rule for bank.AppendSendRestriction: coins
// leaving a listed address may only go to its registered recovery address.
// SendCoins and InputOutputCoins apply this rule to fees, fee allowances of a
// listed granter, bank sends, IBC escrow or burns, gov deposits, contract
// funds, the axelarnet general message dust debit and nexus asset locks.
func (l *Lock) SendRestriction() banktypes.SendRestrictionFn {
	return func(ctx context.Context, from, to sdk.AccAddress, amount sdk.Coins) (sdk.AccAddress, error) {
		sctx := sdk.UnwrapSDKContext(ctx)
		if !l.active(sctx) || !l.cfg.isListed(from) || l.cfg.isRecovery(from, to) {
			return to, nil
		}
		return nil, lockedf("coins of %s may only go to the recovery address", from)
	}
}

// StakingBank wraps the bank keeper given to x/staking. DelegateCoins does not
// apply the send restriction, so a new delegation from the balance of a
// listed address is rejected at the keeper boundary. The message rules
// stop redelegation and cancel unbonding in ante and message dispatch.
type StakingBank struct {
	stakingtypes.BankKeeper
	L *Lock
}

// DelegateCoinsFromAccountToModule applies the lock to the direct staking
// debit.
func (b StakingBank) DelegateCoinsFromAccountToModule(ctx context.Context, sender sdk.AccAddress, module string, amt sdk.Coins) error {
	l, sctx := b.L, sdk.UnwrapSDKContext(ctx)
	if l.active(sctx) && l.cfg.isListed(sender) {
		return lockedf("%s may not delegate", sender)
	}
	return b.BankKeeper.DelegateCoinsFromAccountToModule(ctx, sender, module, amt)
}

// Router wraps the message router held by the authz, CosmWasm and IBC transfer
// keepers. BaseApp runs top-level messages on its original router after
// ante applies the rules and fee payer requirement.
//
// The router refuses dispatched messages with a listed signer. Listed
// signers may act only in top-level messages of sponsored transactions.
// Every decoded wrapper level is checked for listed signers.
//
// The auxiliary batch and reward refund servers hold the concrete BaseApp
// router and are not wrapped. Their inner messages must have the signer of
// the wrapper, so a listed inner signer needs a listed wrapper signer, which
// the Decorator (top level) or this Router (dispatched wrapper) refuses.
type Router struct {
	Inner baseapp.MessageRouter
	L     *Lock
}

// Handler returns the inner handler wrapped with the lock check.
func (r Router) Handler(msg sdk.Msg) baseapp.MsgServiceHandler { return r.wrap(r.Inner.Handler(msg)) }

// HandlerByTypeURL returns the inner handler wrapped with the lock check.
func (r Router) HandlerByTypeURL(typeURL string) baseapp.MsgServiceHandler {
	return r.wrap(r.Inner.HandlerByTypeURL(typeURL))
}

func (r Router) wrap(h baseapp.MsgServiceHandler) baseapp.MsgServiceHandler {
	if h == nil {
		return nil
	}
	return func(ctx sdk.Context, msg sdk.Msg) (*sdk.Result, error) {
		if r.L.active(ctx) {
			involved, err := r.L.checkMsg(ctx, msg, 0)
			if err != nil {
				return nil, err
			}
			if involved {
				return nil, lockedf("listed accounts may act only in transactions paid by a fee payer")
			}
		}
		return h(ctx, msg)
	}
}

// Decorator is the ante decorator. Place it before any fee deduction and
// before signature verification. BaseApp discards ante state on error.
type Decorator struct{ L *Lock }

// AnteHandle rejects a transaction that involves a listed address (as signer
// of a message at any depth, as fee payer or as fee granter) unless every
// message with a listed signer is allowed and the fee is paid by the
// configured fee payer set, without a fee granter, and is not zero.
func (d Decorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	l := d.L
	if !l.active(ctx) {
		return next(ctx, tx, simulate)
	}
	msgs := tx.GetMsgs()
	if len(msgs) == 0 {
		// Nothing to check, and FeePayer() would panic on an empty signer
		// list. baseapp refuses transactions without messages before the
		// ante handler runs.
		return next(ctx, tx, simulate)
	}
	involved := false
	for _, m := range msgs {
		if err := l.checkCW20Allowance(m); err != nil {
			return ctx, err
		}
		if set, ok := m.(*distrtypes.MsgSetWithdrawAddress); ok && len(msgs) != 1 {
			wallet, err := l.addr.StringToBytes(set.DelegatorAddress)
			if err == nil && l.cfg.isListed(wallet) {
				return ctx, lockedf("set the withdraw address in a separate transaction")
			}
		}
		sub, err := l.checkMsg(ctx, m, 0)
		if err != nil {
			return ctx, err
		}
		involved = involved || sub
	}
	feeTx, ok := tx.(sdk.FeeTx)
	if !ok {
		if involved {
			return ctx, lockedf("transaction without fee information")
		}
		return next(ctx, tx, simulate)
	}
	payer := feeTx.FeePayer()
	protoTx, ok := tx.(interface{ GetProtoTx() *txtypes.Tx })
	var explicitPayer, granter string
	if ok {
		fee := protoTx.GetProtoTx().GetAuthInfo().GetFee()
		explicitPayer, granter = fee.GetPayer(), fee.GetGranter()
		granterAddr, err := l.addr.StringToBytes(granter)
		if err == nil && l.cfg.isListed(granterAddr) {
			return ctx, lockedf("fee grants of listed accounts are not allowed")
		}
	}
	if involved || l.cfg.isListed(payer) {
		if explicitPayer == "" || !l.cfg.isFeePayer(payer) {
			return ctx, lockedf("fee must be paid by one of the configured fee payers")
		}
		if granter != "" {
			return ctx, lockedf("fee grants are not allowed")
		}
		if feeTx.GetFee().IsZero() {
			return ctx, lockedf("fee must not be zero")
		}
	}
	return next(ctx, tx, simulate)
}

// ContractDecorator runs metered contract owner checks after fee and signature
// verification. The Wasm engine checks again when executing.
type ContractDecorator struct{ L *Lock }

func (d ContractDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if d.L.active(ctx) {
		for _, msg := range tx.GetMsgs() {
			if err := d.L.checkContractTree(ctx, msg); err != nil {
				return ctx, err
			}
		}
	}
	return next(ctx, tx, simulate)
}

func (l *Lock) checkContractTree(ctx sdk.Context, msg sdk.Msg) error {
	if err := l.checkCW20Allowance(msg); err != nil {
		return err
	}
	if err := l.checkCW721Approval(ctx, msg); err != nil {
		return err
	}
	inner, err := innerMessages(msg)
	if err != nil {
		return err
	}
	for _, m := range inner {
		if err := l.checkContractTree(ctx, m); err != nil {
			return err
		}
	}
	return nil
}
