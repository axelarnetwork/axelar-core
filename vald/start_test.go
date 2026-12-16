package vald

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	abci "github.com/cometbft/cometbft/abci/types"
	sdkClient "github.com/cosmos/cosmos-sdk/client"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/app"
	"github.com/axelarnetwork/axelar-core/vald/config"
	"github.com/axelarnetwork/axelar-core/vald/evm"
	evmRPC "github.com/axelarnetwork/axelar-core/vald/evm/rpc"
	evmTypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	"github.com/axelarnetwork/axelar-core/x/multisig/types"
	tmEvents "github.com/axelarnetwork/tm-events/events"
)

// proof of concept for the panic mechanism used in the listen(...) function to panic when it takes too long to see new blocks
func TestPanic(t *testing.T) {
	testTimeout, testCancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer testCancel()

	assert.Panics(t, func() {
		timer := time.AfterFunc(0, func() {})
		defer timer.Stop()
		blockTimeout, timeoutCancel := context.WithCancel(context.Background())
		var blocksSeen atomic.Uint64 // Atomic type is used to prevent a false positive data race error.
		newBlock := func() {
			timer.Stop()
			timer = time.AfterFunc(200*time.Millisecond, func() {
				timeoutCancel()
			})
			blocksSeen.Add(1)
		}

		go func() {
			for i := 0; i < 100; i++ {
				newBlock()
			}
			time.Sleep(1 * time.Second)
			newBlock()
		}()

		select {
		case <-testTimeout.Done():
			return
		case <-blockTimeout.Done():
			assert.Equal(t, uint64(100), blocksSeen.Load())
			panic("no new blocks discovered, is the chain halted?")
		}
	})
}

// TestEventFiltering is a regression test for the event filter bug where KeygenStarted
// events were incorrectly matching the SigningStarted filter due to proto package incompatibility.
// See: https://github.com/axelarnetwork/tm-events/pull/64
func TestEventFiltering(t *testing.T) {
	app.SetConfig()

	// event from an actual devnet run that made vald panic because the filter let it through to the signing manager
	keygenEvent := abci.Event{
		Type: "axelar.multisig.v1beta1.KeygenStarted",
		Attributes: []abci.EventAttribute{
			{Key: "key_id", Value: `"ganache-0-genesis"`, Index: true},
			{Key: "module", Value: `"multisig"`, Index: true},
			{Key: "participants", Value: `["axelarvaloper19d6df2msak8eh9j4ehrs4je9hq64f3e6jjvnza","axelarvaloper19wcjfyvvw3yhpf65u3t2d0n6ekj7jgsgn9ynzp","axelarvaloper1fcxl0l3mse6eqg3ewgkx7n8l2dpgvaeyglruh8","axelarvaloper10xen9gatvyyt8capt2r9c4sjw46u5ctld5zvj2","axelarvaloper1av825z9wnty9nwu3a0tp73lc46gnng0m04demv"]`, Index: true},
			{Key: "msg_index", Value: "0", Index: true},
		},
	}

	eventWithHeight := tmEvents.ABCIEventWithHeight{
		Event:  keygenEvent,
		Height: 1832,
	}

	// Create filters for both event types
	keygenFilter := tmEvents.Filter[*types.KeygenStarted]()
	signingFilter := tmEvents.Filter[*types.SigningStarted]()

	keygenMatches := keygenFilter(eventWithHeight)
	signingMatches := signingFilter(eventWithHeight)

	// KeygenStarted event should match KeygenStarted filter
	assert.True(t, keygenMatches, "KeygenStarted event should match KeygenStarted filter")

	// KeygenStarted event should NOT match SigningStarted filter
	// This was the bug: when using gogo/protobuf instead of gogoproto, proto.MessageName()
	// returned empty strings, causing all filters to match all events
	assert.False(t, signingMatches, "KeygenStarted event should NOT match SigningStarted filter")
}

// newEVMRPCServer returns a JSON-RPC server that answers eth_blockNumber and reports every transaction as not found.
// While available is false it fails every request, like an endpoint behind a halted chain.
func newEVMRPCServer(t *testing.T, available *atomic.Bool) *httptest.Server {
	type request struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	type response struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  any             `json:"result"`
	}

	respond := func(req request) response {
		resp := response{JSONRPC: "2.0", ID: req.ID}
		if req.Method == "eth_blockNumber" {
			resp.Result = "0x64"
		}
		return resp
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !available.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}

		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)

		w.Header().Set("Content-Type", "application/json")
		var batch []request
		if json.Unmarshal(body, &batch) == nil {
			resps := make([]response, len(batch))
			for i, req := range batch {
				resps[i] = respond(req)
			}
			assert.NoError(t, json.NewEncoder(w).Encode(resps))
			return
		}

		var req request
		assert.NoError(t, json.Unmarshal(body, &req))
		assert.NoError(t, json.NewEncoder(w).Encode(respond(req)))
	}))
	t.Cleanup(server.Close)

	return server
}

func TestCreateEVMMgr_UnreachableEndpoint(t *testing.T) {
	t.Cleanup(func() { cleanupCommands = nil })

	var healthy, recovering atomic.Bool
	healthy.Store(true)
	healthyServer := newEVMRPCServer(t, &healthy)
	recoveringServer := newEVMRPCServer(t, &recovering)

	cfg := config.DefaultValdConfig()
	cfg.EVMConfig = []evmTypes.EVMConfig{
		{Name: "Ethereum", RPCAddr: healthyServer.URL, WithBridge: true, FinalityOverride: evmRPC.Confirmation},
		{Name: "Avalanche", RPCAddr: "http://127.0.0.1:1", WithBridge: true, FinalityOverride: evmRPC.Confirmation},
		{Name: "Polygon", RPCAddr: recoveringServer.URL, WithBridge: true, FinalityOverride: evmRPC.Confirmation},
	}

	var mgr *evm.Mgr
	assert.NotPanics(t, func() { mgr = createEVMMgr(cfg, sdkClient.Context{}, nil, nil) })

	txIDs := []common.Hash{common.HexToHash("0x01")}

	receipts, err := mgr.GetTxReceiptsIfFinalized("Ethereum", txIDs, 1)
	assert.NoError(t, err)
	assert.ErrorIs(t, receipts[0].Err(), ethereum.NotFound, "chains with a working endpoint are served")

	receipts, err = mgr.GetTxReceiptsIfFinalized("Avalanche", txIDs, 1)
	assert.NoError(t, err)
	assert.ErrorContains(t, receipts[0].Err(), "connection refused")

	receipts, err = mgr.GetTxReceiptsIfFinalized("Polygon", txIDs, 1)
	assert.NoError(t, err)
	assert.ErrorContains(t, receipts[0].Err(), "Service Unavailable")

	recovering.Store(true)

	receipts, err = mgr.GetTxReceiptsIfFinalized("Polygon", txIDs, 1)
	assert.NoError(t, err)
	assert.ErrorIs(t, receipts[0].Err(), ethereum.NotFound, "the endpoint is used once it becomes reachable")
}
