package recoverylock

import (
	"bytes"
	"maps"
	"slices"
)

// exitField says what an exit message field may hold.
type exitField int

const (
	exitAny      exitField = iota // any value, checked by the contract
	exitAbsent                    // absent or null
	exitPayee                     // absent, null, the signer or the recovery address
	exitRecovery                  // the recovery address
)

// exitKinds lists, per contract kind, the exit and claim messages a listed
// wallet may send to a contract whose code checksum is in exit_codes, and
// the fields each message may carry. Every listed message pays the sender
// (the listed wallet) in the source matched to each checksum, or the
// address in a field marked exitPayee. Other fields and other messages are
// refused.
//
//	cw20-stake (DAO DAO v1.0.0, v2.1.0): unstake, claim
//	cw20-stake-external-rewards (DAO DAO v1.0.0): claim
//	dao-voting-token-staked (DAO DAO v2.4.0, v2.7.0): unstake, claim
//	dao-voting-cw721-staked (DAO DAO v2.1.0, v2.4.0): unstake, claim_nfts
//	wyndex-stake (WYNDex v2.0.0): unbond, claim, withdraw_rewards
//	wynd-stake (WYND DAO v1.2.1): unbond, claim, withdraw_rewards
//
// withdraw_rewards pays the receiver field, or the sender when it is absent;
// its owner field withdraws another owner's rewards and must be absent.
var exitKinds = map[string]map[string]map[string]exitField{
	"cw20": {
		"transfer": {"amount": exitAny, "recipient": exitRecovery},
	},
	"cw721": {
		"transfer_nft": {"token_id": exitAny, "recipient": exitRecovery},
	},
	"cw20-stake": {
		"unstake": {"amount": exitAny},
		"claim":   {},
	},
	"cw20-stake-external-rewards": {
		"claim": {},
	},
	"dao-voting-token-staked": {
		"unstake": {"amount": exitAny},
		"claim":   {},
	},
	"dao-voting-cw721-staked": {
		"unstake":    {"token_ids": exitAny},
		"claim_nfts": {},
	},
	"wyndex-stake": {
		"unbond":           {"tokens": exitAny, "unbonding_period": exitAny},
		"claim":            {},
		"withdraw_rewards": {"owner": exitAbsent, "receiver": exitPayee},
	},
	"wynd-stake": {
		"unbond":           {"tokens": exitAny, "unbonding_period": exitAny},
		"claim":            {},
		"withdraw_rewards": {"owner": exitAbsent, "receiver": exitPayee},
	},
}

// checkPositionExit checks a contract execute message of a listed signer
// against the exit messages of the contract kind. The JSON is parsed
// strictly (duplicate keys at any level and trailing data are refused); the
// message must have exactly one top-level key holding an object.
func (l *Lock) checkPositionExit(kind string, msg, signer []byte) error {
	msgs := exitKinds[kind]
	v, err := strictJSON(msg)
	if err != nil {
		return lockedf("contract message: %v", err)
	}
	top, ok := v.(map[string]any)
	if !ok || len(top) != 1 {
		return lockedf("contract message must be an object with exactly one key")
	}
	for _, key := range slices.Sorted(maps.Keys(top)) {
		x := top[key]
		fields, ok := msgs[key]
		if !ok {
			return lockedf("contract message %q is not an exit message of a %s contract", key, kind)
		}
		body, ok := x.(map[string]any)
		if !ok {
			return lockedf("contract message %q must hold an object", key)
		}
		for _, name := range slices.Sorted(maps.Keys(fields)) {
			if fields[name] == exitRecovery {
				addr, ok := body[name].(string)
				if !ok || l.checkDestination(addr, signer, false) != nil {
					return lockedf("contract message %q requires the recovery address in %s", key, name)
				}
			}
		}
		for _, name := range slices.Sorted(maps.Keys(body)) {
			val := body[name]
			kindOf, ok := fields[name]
			if !ok {
				return lockedf("contract message %q field %s is not allowed", key, name)
			}
			switch kindOf {
			case exitAny, exitRecovery:
			case exitAbsent:
				if val != nil {
					return lockedf("contract message %q field %s must be absent", key, name)
				}
			case exitPayee:
				if val == nil {
					continue
				}
				s, ok := val.(string)
				if !ok {
					return lockedf("contract message %q field %s must be an address", key, name)
				}
				addr, err := l.addr.StringToBytes(s)
				if err != nil || (!bytes.Equal(addr, signer) && !l.cfg.isRecovery(signer, addr)) {
					return lockedf("contract message %q field %s may only be the wallet or the recovery address", key, name)
				}
			default:
				return lockedf("contract message %q field %s has no check", key, name)
			}
		}
	}
	return nil
}
