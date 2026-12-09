package recoverylock

import (
	"encoding/json"

	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// cw20Spends lists contract actions that spend a balance attributed to owner.
var cw20Spends = []string{"transfer_from", "send_from", "burn_from", "withdraw_rewards"}

// checkCW20Allowance requires a direct recovery message for a listed owner's
// CW20 balance.
func (l *Lock) checkCW20Allowance(msg sdk.Msg) error {
	execute, ok := msg.(*wasmtypes.MsgExecuteContract)
	if !ok {
		return nil
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(execute.Msg, &top) != nil {
		return nil
	}
	for _, spend := range cw20Spends {
		raw, ok := top[spend]
		if !ok {
			continue
		}
		var body map[string]json.RawMessage
		if json.Unmarshal(raw, &body) != nil {
			continue
		}
		if !l.listedField(body, "owner") {
			continue
		}
		return lockedf("contract action %s of a listed owner requires a direct recovery message", spend)
	}
	return nil
}

// listedField reports whether body[key] is a string holding a listed address.
func (l *Lock) listedField(body map[string]json.RawMessage, key string) bool {
	addr, ok := l.addressField(body, key)
	return ok && l.cfg.isListed(addr)
}

func (l *Lock) addressField(body map[string]json.RawMessage, key string) ([]byte, bool) {
	var s string
	if json.Unmarshal(body[key], &s) != nil {
		return nil, false
	}
	addr, err := l.addr.StringToBytes(s)
	return addr, err == nil
}
