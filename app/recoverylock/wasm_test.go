package recoverylock

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"testing"

	storetypes "cosmossdk.io/store/types"
	wasmkeeper "github.com/CosmWasm/wasmd/x/wasm/keeper"
	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	wasmvm "github.com/CosmWasm/wasmvm/v2"
	vmtypes "github.com/CosmWasm/wasmvm/v2/types"
	"github.com/cosmos/cosmos-sdk/codec/address"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"
)

type contractState struct {
	code  []byte
	owner string
}

func (s *contractState) QuerySmart(context.Context, sdk.AccAddress, []byte) ([]byte, error) {
	return []byte(fmt.Sprintf(`{"owner":%q}`, s.owner)), nil
}

func (*contractState) GetContractInfo(context.Context, sdk.AccAddress) *wasmtypes.ContractInfo {
	return &wasmtypes.ContractInfo{CodeID: 1}
}

func (s *contractState) GetCodeInfo(context.Context, uint64) *wasmtypes.CodeInfo {
	return &wasmtypes.CodeInfo{CodeHash: s.code}
}

type executeSpy struct {
	wasmtypes.MsgServer
	calls int
}

func (s *executeSpy) ExecuteContract(context.Context, *wasmtypes.MsgExecuteContract) (*wasmtypes.MsgExecuteContractResponse, error) {
	s.calls++
	return &wasmtypes.MsgExecuteContractResponse{}, nil
}

type engineSpy struct {
	wasmtypes.WasmEngine
	calls int
}

func (s *engineSpy) Execute(wasmvm.Checksum, vmtypes.Env, vmtypes.MessageInfo, []byte, wasmvm.KVStore,
	wasmvm.GoAPI, wasmvm.Querier, wasmvm.GasMeter, uint64, vmtypes.UFraction,
) (*vmtypes.ContractResult, uint64, error) {
	s.calls++
	return &vmtypes.ContractResult{}, 0, nil
}

func TestRecoveryLockWasmChecks(t *testing.T) {
	ac := address.NewBech32Codec(AddressPrefix)
	encode := func(value byte) ([]byte, string) {
		raw := bytes.Repeat([]byte{value}, 20)
		addr, err := ac.BytesToString(raw)
		require.NoError(t, err)
		return raw, addr
	}
	wallet, owner := encode(1)
	recovery, vault := encode(2)
	_, contract := encode(3)
	_, spender := encode(4)
	code := bytes.Repeat([]byte{5}, 32)
	state := &contractState{owner: owner, code: code}
	l := &Lock{addr: ac, querier: state, cfg: &Config{
		chainID: mainnetChainID, activationHeight: 1,
		recoveries: map[string][]byte{string(wallet): recovery},
		exitCodes:  map[string]string{hex.EncodeToString(code): "cw20"},
	}}
	ctx := sdk.Context{}.WithContext(context.Background()).WithChainID(mainnetChainID).WithBlockHeight(1).
		WithGasMeter(storetypes.NewInfiniteGasMeter())
	for _, action := range []string{"transfer_from", "send_from", "burn_from", "withdraw_rewards"} {
		msg := &wasmtypes.MsgExecuteContract{Sender: spender, Contract: contract, Msg: []byte(fmt.Sprintf(`{%q:{"owner":%q}}`, action, owner))}
		require.ErrorIs(t, l.checkCW20Allowance(msg), ErrLocked, action)
	}
	for _, action := range []string{"transfer_nft", "send_nft", "burn", "approve", "revoke"} {
		msg := &wasmtypes.MsgExecuteContract{Sender: spender, Contract: contract, Msg: []byte(fmt.Sprintf(`{%q:{"token_id":"1"}}`, action))}
		require.ErrorIs(t, l.checkCW721Approval(ctx, msg), ErrLocked, action)
	}
	msg := &wasmtypes.MsgExecuteContract{Sender: owner, Contract: contract, Msg: []byte(fmt.Sprintf(`{"transfer":{"amount":"1","recipient":%q}}`, vault))}
	require.NoError(t, l.checkWasmExit(ctx, msg, wallet))
	spy := &executeSpy{}
	server := wasmMsgServer{MsgServer: spy, lock: l}
	state.code = bytes.Repeat([]byte{6}, 32)
	_, err := server.ExecuteContract(ctx, msg)
	require.ErrorIs(t, err, ErrLocked)
	require.Zero(t, spy.calls)
	state.code = code
	_, err = server.ExecuteContract(ctx, msg)
	require.NoError(t, err)
	require.Equal(t, 1, spy.calls)

	vm := &engineSpy{}
	engine := wasmEngine{WasmEngine: vm, lock: l}
	env := vmtypes.Env{Contract: vmtypes.ContractInfo{Address: contract}}
	invoke := func(ctx sdk.Context, checksum []byte, sender string, payload []byte) error {
		_, _, err := engine.Execute(checksum, env, vmtypes.MessageInfo{Sender: sender}, payload,
			nil, wasmvm.GoAPI{}, wasmkeeper.QueryHandler{Ctx: ctx}, nil, 0, vmtypes.UFraction{})
		return err
	}
	require.ErrorIs(t, invoke(ctx, code, owner, msg.Msg), ErrLocked)
	direct := ctx.WithValue(directExecuteKey{}, msg)
	require.ErrorIs(t, invoke(direct, bytes.Repeat([]byte{6}, 32), owner, msg.Msg), ErrLocked)
	allowance := []byte(fmt.Sprintf(`{"transfer_from":{"owner":%q}}`, owner))
	require.ErrorIs(t, invoke(ctx, code, spender, allowance), ErrLocked)
	require.ErrorIs(t, invoke(ctx, code, spender, []byte(`{"transfer_nft":{"token_id":"1"}}`)), ErrLocked)
	require.Zero(t, vm.calls)
	require.NoError(t, invoke(direct, code, owner, msg.Msg))
	require.NoError(t, invoke(ctx.WithBlockHeight(0), code, spender, allowance))
	require.Equal(t, 2, vm.calls)

}
