package recoverylock

import (
	"bytes"
	"context"
	"encoding/hex"

	wasmkeeper "github.com/CosmWasm/wasmd/x/wasm/keeper"
	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	wasmvm "github.com/CosmWasm/wasmvm/v2"
	vmtypes "github.com/CosmWasm/wasmvm/v2/types"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/gogoproto/grpc"
	googlegrpc "google.golang.org/grpc"
)

// WasmOptions protects executions entering through the Wasm keeper and
// outgoing dispatch through native and custom Wasm messages.
func (l *Lock) WasmOptions() []wasmkeeper.Option {
	return []wasmkeeper.Option{
		wasmkeeper.WithWasmEngineDecorator(func(next wasmtypes.WasmEngine) wasmtypes.WasmEngine {
			return wasmEngine{WasmEngine: next, lock: l}
		}),
		wasmkeeper.WithMessageHandlerDecorator(func(next wasmkeeper.Messenger) wasmkeeper.Messenger {
			return wasmMessenger{next: next, lock: l}
		}),
	}
}

type wasmEngine struct {
	wasmtypes.WasmEngine
	lock *Lock
}

func (e wasmEngine) Execute(code wasmvm.Checksum, env vmtypes.Env, info vmtypes.MessageInfo, msg []byte, store wasmvm.KVStore,
	api wasmvm.GoAPI, querier wasmvm.Querier, gas wasmvm.GasMeter, limit uint64, cost vmtypes.UFraction,
) (*vmtypes.ContractResult, uint64, error) {
	var ctx sdk.Context
	switch q := querier.(type) {
	case wasmkeeper.QueryHandler:
		ctx = q.Ctx
	case *wasmkeeper.QueryHandler:
		ctx = q.Ctx
	default:
		return nil, 0, lockedf("missing Wasm execution context")
	}
	if e.lock.active(ctx) {
		sender, err := e.lock.addr.StringToBytes(info.Sender)
		if err != nil {
			return nil, 0, err
		}
		if e.lock.cfg.isListed(sender) {
			direct, _ := ctx.Value(directExecuteKey{}).(*wasmtypes.MsgExecuteContract)
			if direct == nil || info.Sender != direct.Sender || env.Contract.Address != direct.Contract || !bytes.Equal(msg, direct.Msg) {
				return nil, 0, lockedf("listed sender requires a direct recovery execute")
			}
			kind, ok := e.lock.cfg.exitCodes[hex.EncodeToString(code)]
			if !ok {
				return nil, 0, lockedf("contract code is not approved for recovery exits")
			}
			if err := e.lock.checkPositionExit(kind, msg, sender); err != nil {
				return nil, 0, err
			}
		}
		execute := &wasmtypes.MsgExecuteContract{Sender: info.Sender, Contract: env.Contract.Address, Msg: msg}
		if err := e.lock.checkCW20Allowance(execute); err != nil {
			return nil, 0, err
		}
		if err := e.lock.checkCW721Approval(ctx, execute); err != nil {
			return nil, 0, err
		}
	}
	return e.WasmEngine.Execute(code, env, info, msg, store, api, querier, gas, limit, cost)
}

type wasmMessenger struct {
	next wasmkeeper.Messenger
	lock *Lock
}

func (m wasmMessenger) DispatchMsg(ctx sdk.Context, address sdk.AccAddress, port string, msg vmtypes.CosmosMsg) ([]sdk.Event, [][]byte, [][]*codectypes.Any, error) {
	if m.lock.active(ctx) && m.lock.cfg.isListed(address) {
		return nil, nil, nil, lockedf("listed account cannot dispatch contract messages")
	}
	return m.next.DispatchMsg(ctx, address, port, msg)
}

type directExecuteKey struct{}

// MsgRegistrar wraps the Wasm message server registration while preserving all
// other service registrations.
type MsgRegistrar struct {
	grpc.Server
	L *Lock
}

func (r MsgRegistrar) RegisterService(desc *googlegrpc.ServiceDesc, server any) {
	if desc.ServiceName == "cosmwasm.wasm.v1.Msg" {
		server = wasmMsgServer{MsgServer: server.(wasmtypes.MsgServer), lock: r.L}
	}
	r.Server.RegisterService(desc, server)
}

type wasmMsgServer struct {
	wasmtypes.MsgServer
	lock *Lock
}

func (s wasmMsgServer) ExecuteContract(goCtx context.Context, msg *wasmtypes.MsgExecuteContract) (*wasmtypes.MsgExecuteContractResponse, error) {
	ctx := sdk.UnwrapSDKContext(goCtx)
	if s.lock.active(ctx) {
		sender, err := s.lock.addr.StringToBytes(msg.Sender)
		if err != nil {
			return nil, err
		}
		if s.lock.cfg.isListed(sender) {
			if err := s.lock.checkWasmExit(ctx, msg, sender); err != nil {
				return nil, err
			}
			goCtx = ctx.WithValue(directExecuteKey{}, msg)
		}
	}
	return s.MsgServer.ExecuteContract(goCtx, msg)
}

type ContractReader interface {
	QuerySmart(ctx context.Context, contract sdk.AccAddress, request []byte) ([]byte, error)
	GetContractInfo(ctx context.Context, addr sdk.AccAddress) *wasmtypes.ContractInfo
	GetCodeInfo(ctx context.Context, codeID uint64) *wasmtypes.CodeInfo
}

func (l *Lock) checkWasmExit(ctx sdk.Context, msg *wasmtypes.MsgExecuteContract, signer []byte) error {
	if len(msg.Funds) != 0 || l.querier == nil {
		return lockedf("recovery requires a contract exit without attached funds")
	}
	contract, err := l.addr.StringToBytes(msg.Contract)
	if err != nil {
		return err
	}
	info := l.querier.GetContractInfo(ctx, contract)
	if info == nil {
		return lockedf("contract not found")
	}
	code := l.querier.GetCodeInfo(ctx, info.CodeID)
	if code == nil {
		return lockedf("contract code not found")
	}
	kind, ok := l.cfg.exitCodes[hex.EncodeToString(code.CodeHash)]
	if !ok {
		return lockedf("contract code is not approved for recovery exits")
	}
	return l.checkPositionExit(kind, msg.Msg, signer)
}
