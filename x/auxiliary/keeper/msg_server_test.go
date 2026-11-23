package keeper_test

import (
	"context"
	"fmt"
	"testing"

	bam "github.com/cosmos/cosmos-sdk/baseapp"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"

	appParams "github.com/axelarnetwork/axelar-core/app/params"
	"github.com/axelarnetwork/axelar-core/testutils/fake"
	"github.com/axelarnetwork/axelar-core/testutils/rand"
	rand2 "github.com/axelarnetwork/axelar-core/testutils/rand"
	"github.com/axelarnetwork/axelar-core/x/auxiliary/keeper"
	"github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	evmTypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	vote "github.com/axelarnetwork/axelar-core/x/vote/exported"
	votetypes "github.com/axelarnetwork/axelar-core/x/vote/types"
	"github.com/axelarnetwork/utils/slices"
	. "github.com/axelarnetwork/utils/test"
)

func TestBatching(t *testing.T) {
	var (
		ctx              sdk.Context
		msgServer        types.MsgServiceServer
		msgServiceRouter *bam.MsgServiceRouter

		batchRequest         *types.BatchRequest
		messagehandlerCalled bool
		sender               sdk.AccAddress
		innerMessages        []sdk.Msg
	)

	givenMsgServer := Given("an Auxiliary msg server", func() {
		encCfg := appParams.MakeEncodingConfig()
		ctx = rand2.Context(fake.NewMultiStore(), t)
		msgServiceRouter = bam.NewMsgServiceRouter()

		messagehandlerCalled = false
		sender = rand.AccAddr()
		innerMessages = slices.Expand2(func() sdk.Msg {
			return votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3))))
		}, int(rand2.I64Between(2, 10)))

		msgServer = keeper.NewMsgServer(msgServiceRouter, encCfg.Codec, fakeUpgradeKeeper{})
	})

	withBatchRequest := func() GivenStatement {
		return Given("a batch request", func() {
			batchRequest = types.NewBatchRequest(sender, innerMessages)
		})

	}

	failedHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		messagehandlerCalled = true
		return &sdk.Result{}, fmt.Errorf("failed to execute message")
	}

	nonDeterministicFailedHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		messagehandlerCalled = true
		return &sdk.Result{}, sdkerrors.ErrInvalidRequest.Wrapf("got %p", new(int))
	}

	// the event holds the address of a fresh allocation, so it differs between executions
	nonDeterministicEventHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		messagehandlerCalled = true
		sdk.UnwrapSDKContext(ctx).EventManager().EmitEvents(sdk.Events{
			sdk.NewEvent("executed", sdk.NewAttribute("ack_error", fmt.Sprintf("got %p", new(int)))),
		})
		return &votetypes.VoteResponse{}, nil
	}

	succeededHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		messagehandlerCalled = true
		sdk.UnwrapSDKContext(ctx).EventManager().EmitEvents(sdk.Events{
			sdk.NewEvent("executed"),
		})
		return &sdk.Result{}, nil
	}

	givenMsgServer.
		Branch(
			When("batch is with different signers", func() {
				innerMessages = slices.Expand2(func() sdk.Msg {
					return votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3))))
				}, int(rand2.I64Between(2, 10)))
				innerMessages = append(innerMessages, votetypes.NewVoteRequest(
					rand.AccAddr(),
					vote.PollID(rand.PosI64()),
					evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3))),
				))
				batchRequest = types.NewBatchRequest(sender, innerMessages)
			}).Then("should revert", func(t *testing.T) {
				_, err := msgServer.Batch(sdk.WrapSDKContext(ctx), batchRequest)
				assert.ErrorContains(t, err, "signers mismatch")
			}),

			withBatchRequest().
				When("handler is not registered", func() {}).
				Then("should not revert batch message", func(t *testing.T) {
					res, err := msgServer.Batch(sdk.WrapSDKContext(ctx), batchRequest)
					assert.NoError(t, err)
					assert.False(t, messagehandlerCalled)

					assert.Len(t, res.Responses, len(innerMessages))
					for _, r := range res.Responses {
						assert.Equal(t, "codespace: sdk, code: 6", r.GetErr())
					}

					events := ctx.EventManager().Events()
					failedMessageEvent := types.BatchedMessageFailed{}
					assert.Equal(t, len(innerMessages), len(events))
					assert.True(t, slices.All(events, func(event sdk.Event) bool {
						return events[0].Type == failedMessageEvent.XXX_MessageName()
					}))

				}),

			withBatchRequest().
				When("failed to executed can fail messages", func() {
					registerTestService(msgServiceRouter, failedHandler)
				}).
				Then("should not revert batch message", func(t *testing.T) {
					_, err := msgServer.Batch(sdk.WrapSDKContext(ctx), batchRequest)
					assert.NoError(t, err)
					assert.True(t, messagehandlerCalled)

					events := ctx.EventManager().Events()
					failedMessageEvent := types.BatchedMessageFailed{}
					assert.Equal(t, len(innerMessages), len(events))
					assert.True(t, slices.All(events, func(event sdk.Event) bool {
						return events[0].Type == failedMessageEvent.XXX_MessageName()
					}))

				}),

			withBatchRequest().
				When("messages fail with an error whose text differs on every execution", func() {
					registerTestService(msgServiceRouter, nonDeterministicFailedHandler)
				}).
				Then("should only put the error code into the response", func(t *testing.T) {
					batch := func() []byte {
						ctx := rand2.Context(fake.NewMultiStore(), t)
						res, err := msgServer.Batch(sdk.WrapSDKContext(ctx), batchRequest)
						assert.NoError(t, err)

						for _, r := range res.Responses {
							assert.Equal(t, "codespace: sdk, code: 18", r.GetErr())
						}

						// the full error text is still available off the consensus path
						events := ctx.EventManager().Events()
						assert.Len(t, events, len(innerMessages))
						for _, event := range events {
							assert.Contains(t, eventAttribute(event, "error"), "execution failed: got 0x")
							assert.Contains(t, eventAttribute(event, "error"), "invalid request")
						}

						bz, err := res.Marshal()
						assert.NoError(t, err)
						return bz
					}

					assert.Equal(t, batch(), batch())
				}),

			withBatchRequest().
				When("messages succeed with events whose content differs on every execution", func() {
					registerTestService(msgServiceRouter, nonDeterministicEventHandler)
				}).
				Then("should keep the events out of the response", func(t *testing.T) {
					batch := func() []byte {
						ctx := rand2.Context(fake.NewMultiStore(), t)
						res, err := msgServer.Batch(sdk.WrapSDKContext(ctx), batchRequest)
						assert.NoError(t, err)

						for _, r := range res.Responses {
							assert.NotNil(t, r.GetResult())
							assert.Empty(t, r.GetResult().Events)
							assert.Len(t, r.GetResult().MsgResponses, 1)
						}

						// the events still reach the tx events, off the consensus path
						events := ctx.EventManager().Events()
						assert.Len(t, events, len(innerMessages))
						for _, event := range events {
							assert.Equal(t, "executed", event.Type)
							assert.Contains(t, eventAttribute(event, "ack_error"), "got 0x")
						}

						bz, err := res.Marshal()
						assert.NoError(t, err)
						return bz
					}

					assert.Equal(t, batch(), batch())
				}),

			withBatchRequest().
				When("executed can fail message", func() {
					registerTestService(msgServiceRouter, succeededHandler)
				}).
				Then("should emit message execution events", func(t *testing.T) {
					_, err := msgServer.Batch(sdk.WrapSDKContext(ctx), batchRequest)
					assert.NoError(t, err)
					assert.True(t, messagehandlerCalled)

					events := ctx.EventManager().Events()
					assert.Equal(t, len(batchRequest.Messages), len(events))
					assert.Equal(t, "executed", events[0].Type)

				}),
		).
		Run(t)
}

// TestBatching_LegacyResponses pins the responses of chains that ran a release before deterministic responses: they
// must stay byte for byte what that release wrote, so every later binary can still replay their blocks
func TestBatching_LegacyResponses(t *testing.T) {
	encCfg := appParams.MakeEncodingConfig()
	sender := rand.AccAddr()
	batch := types.NewBatchRequest(sender, []sdk.Msg{
		votetypes.NewVoteRequest(sender, vote.PollID(rand.PosI64()), evmTypes.NewVoteEvents(nexus.ChainName(rand.NormalizedStr(3)))),
	})
	runBatch := func(t *testing.T, router *bam.MsgServiceRouter) *types.BatchResponse {
		server := keeper.NewMsgServer(router, encCfg.Codec, legacyUpgrades)
		res, err := server.Batch(sdk.WrapSDKContext(rand2.Context(fake.NewMultiStore(), t).WithChainID(legacyChainID)), batch)
		require.NoError(t, err)
		require.Len(t, res.Responses, 1)
		return res
	}

	t.Run("a failed message keeps its full error text", func(t *testing.T) {
		router := bam.NewMsgServiceRouter()
		registerTestService(router, func(context.Context, interface{}) (interface{}, error) {
			return &sdk.Result{}, sdkerrors.ErrInvalidRequest.Wrapf("got %p", new(int))
		})

		res := runBatch(t, router)
		assert.Regexp(t, `^execution failed: got 0x[0-9a-f]+: invalid request$`, res.Responses[0].GetErr())
	})

	t.Run("a successful message keeps its events in the response", func(t *testing.T) {
		router := bam.NewMsgServiceRouter()
		registerTestService(router, func(ctx context.Context, _ interface{}) (interface{}, error) {
			sdk.UnwrapSDKContext(ctx).EventManager().EmitEvents(sdk.Events{sdk.NewEvent("executed")})
			return &votetypes.VoteResponse{}, nil
		})

		res := runBatch(t, router)
		require.NotNil(t, res.Responses[0].GetResult())
		require.Len(t, res.Responses[0].GetResult().Events, 1)
		assert.Equal(t, "executed", res.Responses[0].GetResult().Events[0].Type)
	})

	t.Run("a message without a handler keeps the legacy error text", func(t *testing.T) {
		res := runBatch(t, bam.NewMsgServiceRouter())
		assert.Equal(t, "unrecognized message type: /axelar.vote.v1beta1.VoteRequest", res.Responses[0].GetErr())
	})
}

// fakeUpgradeKeeper returns the given done upgrade heights
type fakeUpgradeKeeper map[string]int64

func (f fakeUpgradeKeeper) GetDoneHeight(_ context.Context, name string) (int64, error) {
	return f[name], nil
}

// legacyChainID ran the v1.6 upgrade with v1.6.0/v1.6.1 and has not executed v1.6.2, so it keeps the legacy responses
const legacyChainID = "devnet-amplifier"

var legacyUpgrades = fakeUpgradeKeeper{"v1.6": 31_928_475}

func eventAttribute(event sdk.Event, key string) string {
	for _, attr := range event.Attributes {
		if attr.Key == key {
			return attr.Value
		}
	}
	return ""
}

func registerTestService(msgServiceRouter *bam.MsgServiceRouter, msgHandler func(ctx context.Context, req interface{}) (interface{}, error)) {
	encCfg := appParams.MakeEncodingConfig()
	encCfg.InterfaceRegistry.RegisterImplementations((*sdk.Msg)(nil), &votetypes.VoteRequest{})
	msgServiceRouter.SetInterfaceRegistry(encCfg.InterfaceRegistry)

	handler := func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
		in := new(votetypes.VoteRequest)
		if err := dec(in); err != nil {
			return nil, err
		}

		info := &grpc.UnaryServerInfo{
			Server:     srv,
			FullMethod: "/axelar.vote.v1beta1.MsgService/Vote",
		}

		return interceptor(ctx, in, info, msgHandler)
	}

	var serviceDesc = grpc.ServiceDesc{
		ServiceName: "axelar.vote.v1beta1.MsgService",
		HandlerType: (*votetypes.MsgServiceServer)(nil),
		Methods: []grpc.MethodDesc{
			{
				MethodName: "Vote",
				Handler:    handler,
			},
		},
		Streams:  []grpc.StreamDesc{},
		Metadata: "axelar/vote/v1beta1/service.proto",
	}
	msgServiceRouter.RegisterService(&serviceDesc, TestMsgServer{})
}

type TestMsgServer struct{}

var _ votetypes.MsgServiceClient = TestMsgServer{}

func (m TestMsgServer) Vote(_ context.Context, _ *votetypes.VoteRequest, _ ...grpc.CallOption) (*votetypes.VoteResponse, error) {
	return &votetypes.VoteResponse{}, nil
}

func (m TestMsgServer) UpdateParams(_ context.Context, _ *votetypes.UpdateParamsRequest, _ ...grpc.CallOption) (*votetypes.UpdateParamsResponse, error) {
	return &votetypes.UpdateParamsResponse{}, nil
}
