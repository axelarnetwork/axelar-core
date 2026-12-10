package app_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"cosmossdk.io/log"
	"github.com/CosmWasm/wasmd/x/wasm"
	wasmkeeper "github.com/CosmWasm/wasmd/x/wasm/keeper"
	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	wasmvmtypes "github.com/CosmWasm/wasmvm/v2/types"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/authz"
	ibcclient "github.com/cosmos/ibc-go/v10/modules/core/02-client/types"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/app"
	"github.com/axelarnetwork/axelar-core/app/mock"
	"github.com/axelarnetwork/axelar-core/cmd/axelard/cmd"
	"github.com/axelarnetwork/axelar-core/testutils/fake"
	"github.com/axelarnetwork/axelar-core/testutils/rand"
	"github.com/axelarnetwork/axelar-core/x/ante"
	antemock "github.com/axelarnetwork/axelar-core/x/ante/types/mock"
	auxiliarytypes "github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	evmtypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	multisigtypes "github.com/axelarnetwork/axelar-core/x/multisig/types"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	nexusmock "github.com/axelarnetwork/axelar-core/x/nexus/types/mock"
	permissionexported "github.com/axelarnetwork/axelar-core/x/permission/exported"
	rewardtypes "github.com/axelarnetwork/axelar-core/x/reward/types"
	"github.com/axelarnetwork/utils/funcs"
	. "github.com/axelarnetwork/utils/test"
)

func TestAnteHandlerMessenger_DispatchMsg(t *testing.T) {
	var (
		messenger            wasmkeeper.Messenger
		antehandlerCalled    bool
		messagehandlerCalled bool
		err                  error
	)

	Given("an ante handler messenger", func() {
		antehandlerCalled = false
		messagehandlerCalled = false
		encoder := wasm.MessageEncoders{
			Bank:         func(_ sdk.AccAddress, _ *wasmvmtypes.BankMsg) ([]sdk.Msg, error) { return nil, nil },
			Custom:       func(_ sdk.AccAddress, _ json.RawMessage) ([]sdk.Msg, error) { return nil, nil },
			Distribution: func(_ sdk.AccAddress, _ *wasmvmtypes.DistributionMsg) ([]sdk.Msg, error) { return nil, nil },
			IBC: func(_ sdk.Context, _ sdk.AccAddress, _ string, _ *wasmvmtypes.IBCMsg) ([]sdk.Msg, error) {
				return nil, nil
			},
			Staking: func(_ sdk.AccAddress, _ *wasmvmtypes.StakingMsg) ([]sdk.Msg, error) { return nil, nil },
			Any:     func(_ sdk.Context, _ sdk.AccAddress, _ *wasmvmtypes.AnyMsg) ([]sdk.Msg, error) { return nil, nil },
			Wasm:    func(_ sdk.AccAddress, _ *wasmvmtypes.WasmMsg) ([]sdk.Msg, error) { return nil, nil },
			Gov:     func(_ sdk.AccAddress, _ *wasmvmtypes.GovMsg) ([]sdk.Msg, error) { return nil, nil },
		}

		anteHandler := func(ctx sdk.Context, msgs []sdk.Msg, simulate bool) (sdk.Context, error) {
			antehandlerCalled = true
			return ctx, nil
		}
		messageHandler := wasmkeeper.MessageHandlerFunc(
			func(_ sdk.Context, _ sdk.AccAddress, _ string, _ wasmvmtypes.CosmosMsg) ([]sdk.Event, [][]byte, [][]*codectypes.Any, error) {
				messagehandlerCalled = true
				return nil, nil, nil, nil
			})
		messenger = app.WithAnteHandlers(encoder, anteHandler, messageHandler, app.MakeEncodingConfig().Codec)
	}).Branch(
		When("it dispatches an empty message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "", wasmvmtypes.CosmosMsg{})
		}).
			Then("it should return an error", func(t *testing.T) {
				assert.Error(t, err)
			}),

		When("it dispatches multiple messages of different types", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "", wasmvmtypes.CosmosMsg{
				Bank: &wasmvmtypes.BankMsg{
					Burn: &wasmvmtypes.BurnMsg{
						Amount: wasmvmtypes.Array[wasmvmtypes.Coin]{wasmvmtypes.NewCoin(1, "foo")},
					},
				},
				Staking: &wasmvmtypes.StakingMsg{
					Delegate: &wasmvmtypes.DelegateMsg{
						Validator: "validator",
						Amount:    wasmvmtypes.Coin{Denom: "foo", Amount: "1"},
					},
				},
			})
		}).
			Then("it should return an error", func(t *testing.T) {
				assert.Error(t, err)
			}),

		When("it dispatches multiple messages of the same type", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "", wasmvmtypes.CosmosMsg{
				Bank: &wasmvmtypes.BankMsg{
					Burn: &wasmvmtypes.BurnMsg{
						Amount: wasmvmtypes.Array[wasmvmtypes.Coin]{wasmvmtypes.NewCoin(1, "foo")},
					},
					Send: &wasmvmtypes.SendMsg{
						ToAddress: "recipient",
						Amount:    wasmvmtypes.Array[wasmvmtypes.Coin]{wasmvmtypes.NewCoin(1, "foo")},
					},
				},
			})
		}).
			Then("it should return an error", func(t *testing.T) {
				assert.Error(t, err)
			}),

		When("it dispatches a single message that is neither burn nor ibc send", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "", wasmvmtypes.CosmosMsg{
				Bank: &wasmvmtypes.BankMsg{
					Send: &wasmvmtypes.SendMsg{
						ToAddress: "recipient",
						Amount:    wasmvmtypes.Array[wasmvmtypes.Coin]{wasmvmtypes.NewCoin(1, "foo")},
					},
				},
			})
		}).
			Then("antehandlers should get triggered", func(t *testing.T) {
				assert.True(t, antehandlerCalled)
			}).
			Then("messagehandlers should get triggered", func(t *testing.T) {
				assert.True(t, messagehandlerCalled)
			}).
			Then("the message should get dispatched without error", func(t *testing.T) {
				assert.NoError(t, err)
			}),

		When("it dispatches a single burn message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "", wasmvmtypes.CosmosMsg{
				Bank: &wasmvmtypes.BankMsg{
					Burn: &wasmvmtypes.BurnMsg{
						Amount: wasmvmtypes.Array[wasmvmtypes.Coin]{wasmvmtypes.NewCoin(1, "foo")},
					},
				},
			})
		}).
			Then("antehandlers should get skipped", func(t *testing.T) {
				assert.False(t, antehandlerCalled)
			}).
			Then("messagehandlers should get triggered", func(t *testing.T) {
				assert.True(t, messagehandlerCalled)
			}).
			Then("the message should get dispatched without error", func(t *testing.T) {
				assert.NoError(t, err)
			}),

		When("it dispatches a single ibc send message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "", wasmvmtypes.CosmosMsg{
				IBC: &wasmvmtypes.IBCMsg{
					SendPacket: &wasmvmtypes.SendPacketMsg{
						ChannelID: "channel",
						Data:      []byte("data"),
						Timeout:   wasmvmtypes.IBCTimeout{},
					},
				},
			})
		}).
			Then("antehandlers should get skipped", func(t *testing.T) {
				assert.False(t, antehandlerCalled)
			}).
			Then("messagehandlers should get triggered", func(t *testing.T) {
				assert.True(t, messagehandlerCalled)
			}).
			Then("the message should get dispatched without error", func(t *testing.T) {
				assert.NoError(t, err)
			}),

		When("it dispatches a single custom message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "", wasmvmtypes.CosmosMsg{
				Custom: json.RawMessage(`{"foo":"bar", "baz":1}`),
			})
		}).
			Then("antehandlers should get triggered", func(t *testing.T) {
				assert.True(t, antehandlerCalled)
			}).
			Then("messagehandlers should get triggered", func(t *testing.T) {
				assert.True(t, messagehandlerCalled)
			}).
			Then("the message should get dispatched without error", func(t *testing.T) {
				assert.NoError(t, err)
			}),
		When("it dispatches a single any message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "",
				wasmvmtypes.CosmosMsg{Any: &wasmvmtypes.AnyMsg{
					TypeURL: "type",
					Value:   []byte("value"),
				}},
			)
		}).
			Then("antehandlers should get triggered", func(t *testing.T) {
				assert.True(t, antehandlerCalled)
			}).
			Then("messagehandlers should get triggered", func(t *testing.T) {
				assert.True(t, messagehandlerCalled)
			}).
			Then("the message should get dispatched without error", func(t *testing.T) {
				assert.NoError(t, err)
			}),
	).Run(t)
}

// The wasm dispatch path bypasses the BatchDecorator, so it must run the wrapper checks itself.
// Drive a wrapper message through the Custom encoder and assert the checks fire (and don't panic).
func TestAnteHandlerMessenger_EnforcesWrapperChecks(t *testing.T) {
	wrapperSigner := rand.AccAddr()
	otherSigner := rand.AccAddr()

	// dispatch the given messages through the Custom encoder, which reaches the wrapper checks
	dispatch := func(msgs []sdk.Msg) (bool, error) {
		anteCalled := false
		encoder := wasm.MessageEncoders{
			Custom: func(_ sdk.AccAddress, _ json.RawMessage) ([]sdk.Msg, error) { return msgs, nil },
		}
		anteHandler := func(ctx sdk.Context, _ []sdk.Msg, _ bool) (sdk.Context, error) {
			anteCalled = true
			return ctx, nil
		}
		messageHandler := wasmkeeper.MessageHandlerFunc(
			func(_ sdk.Context, _ sdk.AccAddress, _ string, _ wasmvmtypes.CosmosMsg) ([]sdk.Event, [][]byte, [][]*codectypes.Any, error) {
				return nil, nil, nil, nil
			})
		messenger := app.WithAnteHandlers(encoder, anteHandler, messageHandler, app.MakeEncodingConfig().Codec)

		_, _, _, err := messenger.DispatchMsg(sdk.Context{}, nil, "",
			wasmvmtypes.CosmosMsg{Custom: json.RawMessage(`{"foo":"bar"}`)})
		return anteCalled, err
	}

	// a wrapper whose inner signer differs from the wrapper's is rejected before the ante handler runs
	mismatch := auxiliarytypes.NewBatchRequest(wrapperSigner, []sdk.Msg{&evmtypes.CreateDeployTokenRequest{Sender: otherSigner.String()}})
	anteCalled, err := dispatch([]sdk.Msg{mismatch})
	assert.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	assert.False(t, anteCalled)

	// a RefundMsgRequest with no inner message must not panic in the checks
	assert.NotPanics(t, func() {
		anteCalled, err = dispatch([]sdk.Msg{&rewardtypes.RefundMsgRequest{Sender: wrapperSigner.String()}})
	})
	assert.NoError(t, err)
	assert.True(t, anteCalled)
}

// The wasm dispatch path must unwrap wrapper messages before the message ante handlers run, so
// RestrictedTx checks the role of each wrapped message's signer (for a MsgExec, the granter).
func TestAnteHandlerMessenger_ChecksRoleOfWrappedMsgs(t *testing.T) {
	encCfg := app.MakeEncodingConfig()
	roleHolder := rand.AccAddr()
	permission := &antemock.PermissionMock{
		GetRoleFunc: func(_ sdk.Context, addr sdk.AccAddress) permissionexported.Role {
			if addr.Equals(roleHolder) {
				return permissionexported.ROLE_CHAIN_MANAGEMENT
			}
			return permissionexported.ROLE_UNRESTRICTED
		},
	}
	anteHandler := ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encCfg.Codec))

	dispatch := func(msg sdk.Msg) error {
		encoder := wasm.MessageEncoders{
			Custom: func(_ sdk.AccAddress, _ json.RawMessage) ([]sdk.Msg, error) { return []sdk.Msg{msg}, nil },
		}
		messageHandler := wasmkeeper.MessageHandlerFunc(
			func(_ sdk.Context, _ sdk.AccAddress, _ string, _ wasmvmtypes.CosmosMsg) ([]sdk.Event, [][]byte, [][]*codectypes.Any, error) {
				return nil, nil, nil, nil
			})
		messenger := app.WithAnteHandlers(encoder, anteHandler, messageHandler, encCfg.Codec)

		_, _, _, err := messenger.DispatchMsg(sdk.Context{}, nil, "",
			wasmvmtypes.CosmosMsg{Custom: json.RawMessage(`{"foo":"bar"}`)})
		return err
	}

	startKeygen := func(sender sdk.AccAddress) sdk.Msg {
		return &multisigtypes.StartKeygenRequest{Sender: sender.String(), KeyID: "key-1"}
	}
	execOf := func(granter sdk.AccAddress) sdk.Msg {
		exec := authz.NewMsgExec(rand.AccAddr(), []sdk.Msg{startKeygen(granter)})
		return &exec
	}
	batchOf := func(signer sdk.AccAddress) sdk.Msg {
		return auxiliarytypes.NewBatchRequest(signer, []sdk.Msg{startKeygen(signer)})
	}

	for _, wrap := range []func(sdk.AccAddress) sdk.Msg{execOf, batchOf} {
		assert.NoError(t, dispatch(wrap(roleHolder)))
		assert.ErrorContains(t, dispatch(wrap(rand.AccAddr())), "is not authorized to send transaction")
	}
}

func TestMsgTypeBlacklistMessenger_DispatchMsg(t *testing.T) {
	var (
		messenger wasmkeeper.Messenger
		err       error
	)

	Given("a message handler with blacklisted message types", func() {
		messenger = app.NewMsgTypeBlacklistMessenger()
	}).Branch(
		When("it dispatches an any message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "",
				wasmvmtypes.CosmosMsg{Any: &wasmvmtypes.AnyMsg{
					TypeURL: "type",
					Value:   []byte("value"),
				}},
			)
		}).
			Then("it should return an error that is not 'unknown msg'", func(t *testing.T) {
				assert.Error(t, err)
				assert.NotEqual(t, err, wasmtypes.ErrUnknownMsg)
			}),
		When("it dispatches an IBC  message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "",
				wasmvmtypes.CosmosMsg{IBC: &wasmvmtypes.IBCMsg{SendPacket: &wasmvmtypes.SendPacketMsg{
					ChannelID: "channel",
					Data:      []byte("data"),
					Timeout:   wasmvmtypes.IBCTimeout{},
				}}},
			)
		}).
			Then("it should return an error that is not 'unknown msg'", func(t *testing.T) {
				assert.Error(t, err)
				assert.NotEqual(t, err, wasmtypes.ErrUnknownMsg)
			}),
		When("it dispatches a custom message", func() {
			_, _, _, err = messenger.DispatchMsg(sdk.Context{}, nil, "",
				wasmvmtypes.CosmosMsg{Custom: json.RawMessage(`{"foo":"bar", "baz":1}`)},
			)
		}).
			Then("it should return an 'unknown msg' error", func(t *testing.T) {
				assert.Equal(t, err, wasmtypes.ErrUnknownMsg)
			}),
	).Run(t)
}

func TestNewWasmAppModuleBasicOverride(t *testing.T) {
	wasmModule := app.NewWasmAppModuleBasicOverride(wasm.AppModuleBasic{})
	cdc := app.MakeEncodingConfig().Codec

	genesis := wasmModule.DefaultGenesis(cdc)
	assert.NotEqual(t, genesis, wasm.AppModuleBasic{}.DefaultGenesis(cdc))

	var state wasm.GenesisState
	assert.NoError(t, cdc.UnmarshalJSON(genesis, &state))

	assert.Equal(t, state.Params.InstantiateDefaultPermission, wasmtypes.AccessTypeNobody)
	assert.True(t, state.Params.CodeUploadAccess.Equals(wasmtypes.AllowNobody))
}

func TestICSMiddleWare(t *testing.T) {
	keys := app.CreateStoreKeys()

	testCases := []struct {
		wasm  string
		hooks string
	}{
		{"false", "false"},
		{"true", "false"},
		{"true", "true"}}

	for _, testCase := range testCases {
		t.Run("wasm_enabled:"+testCase.wasm+"-hooks_enabled:"+testCase.hooks, func(t *testing.T) {
			app.WasmEnabled, app.IBCWasmHooksEnabled = testCase.wasm, testCase.hooks
			t.Cleanup(cleanup)

			axelarApp := app.NewAxelarApp(
				log.NewTestLogger(t),
				dbm.NewMemDB(),
				nil,
				true,
				app.MakeEncodingConfig(),
				simtestutil.EmptyAppOptions{},
				[]wasm.Option{},
			)

			// this is the focus of the test, we need to ensure that the hooks and wrapper are correctly set up for each valid wasm/hooks flag combination
			wasmHooks := app.InitWasmHooks(keys)
			ics4Wrapper := app.InitICS4Wrapper(axelarApp.Keepers, wasmHooks)

			ctx := sdk.NewContext(fake.NewMultiStore(), tmproto.Header{}, false, log.NewTestLogger(t))
			packet := &mock.PacketIMock{
				ValidateBasicFunc:    func() error { return nil },
				GetSourcePortFunc:    func() string { return "source port" },
				GetSourceChannelFunc: func() string { return "source channel" },
				GetDestPortFunc:      func() string { return "destination port" },
				GetDestChannelFunc:   func() string { return "destination channel" },
			}

			// these must not panic and return an error unrelated to the wasm hook
			_, err := ics4Wrapper.SendPacket(ctx, packet.GetSourcePort(), packet.GetSourceChannel(), ibcclient.ZeroHeight(), 0, nil)
			assert.ErrorContains(t, err, "channel: channel not found")
			assert.ErrorContains(t, ics4Wrapper.WriteAcknowledgement(ctx, packet, nil), "channel: channel not found")
			_, ok := ics4Wrapper.GetAppVersion(ctx, "port", "channel")
			assert.False(t, ok)
		})
	}
}

func TestMaxSizeOverrideForClient(t *testing.T) {
	msg := wasmtypes.MsgStoreCode{
		Sender:                rand.AccAddr().String(),
		WASMByteCode:          rand.Bytes(5000000),
		InstantiatePermission: nil,
	}
	assert.Error(t, msg.ValidateBasic())

	app.MaxWasmSize = "10000000"
	// ensure the override works no matter if it's server or client side
	app.WasmEnabled = "true"
	_, _ = cmd.NewRootCmd()

	// reset the sender, because the encoding has changed after calling the root cmd from prefix 'cosmos' to 'axelar'
	msg.Sender = rand.AccAddr().String()

	assert.Equal(t, 10000000, wasmtypes.MaxWasmSize)

	assert.NoError(t, msg.ValidateBasic())
}

func TestQueryPlugins(t *testing.T) {
	var (
		nexusK *nexusmock.NexusMock
		req    json.RawMessage
		ctx    sdk.Context
	)

	Given("the nexus keeper", func() {
		ctx = sdk.NewContext(nil, tmproto.Header{}, false, log.NewTestLogger(t))
		nexusK = &nexusmock.NexusMock{}
	}).
		Branch(
			When("request is invalid", func() {
				req = []byte("{\"invalid\"}")
			}).
				Then("it should return an error", func(t *testing.T) {
					_, err := app.NewQueryPlugins(nexusK).Custom(ctx, req)

					assert.ErrorContains(t, err, "invalid Custom query request")
				}),

			When("request is unknown", func() {
				req = []byte("{\"unknown\":{}}")
			}).
				Then("it should return an error", func(t *testing.T) {
					_, err := app.NewQueryPlugins(nexusK).Custom(ctx, req)

					assert.ErrorContains(t, err, "unknown Custom query request")
				}),

			When("request is a nexus wasm query but unknown", func() {
				req = []byte("{\"nexus\":{}}")
			}).
				Then("it should return an error", func(t *testing.T) {
					_, err := app.NewQueryPlugins(nexusK).Custom(ctx, req)

					assert.ErrorContains(t, err, "unknown Nexus query request")
				}),

			When("request is a nexus wasm TxID query", func() {
				req = []byte("{\"nexus\":{\"tx_hash_and_nonce\":{}}}")
			}).
				Then("it should return a TxHashAndNonce response", func(t *testing.T) {
					txHash := [32]byte(rand.Bytes(32))
					index := uint64(rand.PosI64())
					nexusK.CurrIDFunc = func(ctx sdk.Context) ([32]byte, uint64) {
						return txHash, index
					}

					actual, err := app.NewQueryPlugins(nexusK).Custom(ctx, req)

					assert.NoError(t, err)
					assert.Equal(t, fmt.Sprintf("{\"tx_hash\":%s,\"nonce\":%d}", funcs.Must(json.Marshal(txHash)), index), string(actual))
				}),
			When("request is a nexus wasm IsChainRegistered query with empty chain name", func() {
				req = []byte("{\"nexus\":{\"is_chain_registered\":{\"chain\": \"\"}}}")
			}).
				Then("should fail validation", func(t *testing.T) {
					nexusK.GetChainFunc = func(ctx sdk.Context, chain nexus.ChainName) (nexus.Chain, bool) {
						return nexus.Chain{}, true
					}

					_, err := app.NewQueryPlugins(nexusK).Custom(ctx, req)

					assert.ErrorContains(t, err, "invalid chain name")
				}),
			When("request is a nexus wasm IsChainRegistered query", func() {
				req = []byte("{\"nexus\":{\"is_chain_registered\":{\"chain\": \"chain-0\"}}}")
			}).
				Then("it should return a IsChainRegisteredResponse", func(t *testing.T) {
					nexusK.GetChainFunc = func(ctx sdk.Context, chain nexus.ChainName) (nexus.Chain, bool) {
						return nexus.Chain{}, true
					}
					actual, err := app.NewQueryPlugins(nexusK).Custom(ctx, req)

					assert.NoError(t, err)
					assert.Equal(t, "{\"is_registered\":true}", string(actual))
				}),
		).
		Run(t)

}
