package recoverylock

import (
	"encoding/json"

	storetypes "cosmossdk.io/store/types"
	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// CW721OwnerQueryGas limits the gas charged for resolving a CW721 owner.
const CW721OwnerQueryGas = 1_000_000

var cw721Moves = []string{"transfer_nft", "send_nft", "burn", "approve", "revoke"}

// SetContractQuerier supplies the Wasm keeper for contract state checks.
func (l *Lock) SetContractQuerier(q ContractReader) { l.querier = q }

func (l *Lock) checkCW721Approval(ctx sdk.Context, msg sdk.Msg) error {
	execute, ok := msg.(*wasmtypes.MsgExecuteContract)
	if !ok || l.querier == nil {
		return nil
	}
	if sender, err := l.addr.StringToBytes(execute.Sender); err == nil && l.cfg.isListed(sender) {
		return nil
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(execute.Msg, &top) != nil {
		return nil
	}
	for _, move := range cw721Moves {
		raw, ok := top[move]
		if !ok {
			continue
		}
		var body map[string]json.RawMessage
		if json.Unmarshal(raw, &body) != nil {
			continue
		}
		var tokenID string
		if json.Unmarshal(body["token_id"], &tokenID) != nil {
			continue
		}
		contract, err := l.addr.StringToBytes(execute.Contract)
		if err != nil {
			continue
		}
		owner, ok := l.cw721Owner(ctx, contract, tokenID)
		if !ok || !l.cfg.isListed(owner) {
			continue
		}
		return lockedf("cw721 %s of a token of a listed owner requires a direct recovery message", move)
	}
	return nil
}

// cw721Owner returns the owner of tokenID from an owner_of smart query. The
// query runs on a gas meter limited to CW721OwnerQueryGas, and the gas it
// used (the limit if it ran out) is then charged to the context's gas meter.
// It runs with an empty set of contracts loaded in the transaction, so it
// neither gets nor gives the wasm discount for a contract already loaded in
// this transaction, and the gas of everything else in the transaction stays
// as it is without the lock.
func (l *Lock) cw721Owner(ctx sdk.Context, contract sdk.AccAddress, tokenID string) (owner []byte, ok bool) {
	req, err := json.Marshal(map[string]map[string]string{"owner_of": {"token_id": tokenID}})
	if err != nil {
		return nil, false
	}
	meter := storetypes.NewGasMeter(CW721OwnerQueryGas)
	qctx := wasmtypes.WithTxContracts(ctx.WithGasMeter(meter), wasmtypes.NewTxContracts())
	res, err := l.querySmart(qctx, contract, req)
	ctx.GasMeter().ConsumeGas(meter.GasConsumedToLimit(), "recovery lock: cw721 owner_of query")
	if err != nil {
		return nil, false
	}
	var resp struct {
		Owner string `json:"owner"`
	}
	if json.Unmarshal(res, &resp) != nil {
		return nil, false
	}
	owner, err = l.addr.StringToBytes(resp.Owner)
	return owner, err == nil
}

// querySmart runs the query and turns an out of gas panic of the query's own
// gas meter into an error. Any other panic is passed on.
func (l *Lock) querySmart(ctx sdk.Context, contract sdk.AccAddress, req []byte) (res []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			oog, isOOG := r.(storetypes.ErrorOutOfGas)
			if !isOOG {
				panic(r)
			}
			err = lockedf("owner_of query out of gas: %s", oog.Descriptor)
		}
	}()
	return l.querier.QuerySmart(ctx, contract, req)
}
