package keeper_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	mathRand "math/rand"
	"strings"
	"testing"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/query"
	ibctypes "github.com/cosmos/ibc-go/v10/modules/apps/transfer/types"
	channeltypes "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
	ibcclient "github.com/cosmos/ibc-go/v10/modules/core/exported"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/testutils/rand"
	axelarnet "github.com/axelarnetwork/axelar-core/x/axelarnet"
	"github.com/axelarnetwork/axelar-core/x/axelarnet/exported"
	"github.com/axelarnetwork/axelar-core/x/axelarnet/keeper"
	"github.com/axelarnetwork/axelar-core/x/axelarnet/types"
	"github.com/axelarnetwork/axelar-core/x/axelarnet/types/mock"
	axelartestutils "github.com/axelarnetwork/axelar-core/x/axelarnet/types/testutils"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	nexusmock "github.com/axelarnetwork/axelar-core/x/nexus/exported/mock"
	nexustestutils "github.com/axelarnetwork/axelar-core/x/nexus/exported/testutils"
	nexustypes "github.com/axelarnetwork/axelar-core/x/nexus/types"
	"github.com/axelarnetwork/utils/funcs"
	"github.com/axelarnetwork/utils/slices"
	. "github.com/axelarnetwork/utils/test"
)

func TestHandleMsgExecutePendingTransfers(t *testing.T) {
	var (
		server        types.MsgServiceServer
		k             keeper.Keeper
		nexusK        *mock.NexusMock
		bankK         *mock.BankKeeperMock
		transferK     *mock.IBCTransferKeeperMock
		ctx           sdk.Context
		req           *types.ExecutePendingTransfersRequest
		lockableAsset *nexusmock.LockableAssetMock
	)

	givenMsgServer := Given("an axelarnet msg server", func() {
		ctx, k, _, _ = setup(t)
		k.InitGenesis(ctx, types.DefaultGenesisState())
		funcs.MustNoErr(k.SetFeeCollector(ctx, rand.AccAddr()))
		nexusK = &mock.NexusMock{
			GetChainFunc: func(sdk.Context, nexus.ChainName) (nexus.Chain, bool) {
				return exported.Axelarnet, true
			},
			ArchivePendingTransferFunc: func(sdk.Context, nexus.CrossChainTransfer) {},
			GetTransferFeesFunc: func(sdk.Context) sdk.Coins {
				return sdk.Coins{}
			},
			SubTransferFeeFunc:       func(sdk.Context, sdk.Coin) {},
			MarkTransferAsFailedFunc: func(sdk.Context, nexus.CrossChainTransfer) {},
		}
		bankK = &mock.BankKeeperMock{}
		transferK = &mock.IBCTransferKeeperMock{}
		ibcK := keeper.NewIBCKeeper(k, transferK)
		server = keeper.NewMsgServerImpl(k, nexusK, bankK, ibcK)
	})

	whenHasPendingTransfers := When("has pending transfers", func() {
		nexusK.GetTransfersForChainPaginatedFunc = func(ctx sdk.Context, chain nexus.Chain, state nexus.TransferState, pageRequest *query.PageRequest) ([]nexus.CrossChainTransfer, *query.PageResponse, error) {
			return []nexus.CrossChainTransfer{randomTransfer(rand.Denom(3, 10), nexus.ChainName(rand.StrBetween(2, 10)))}, nil, nil
		}
	})

	unlocksCoinSucceeds := When("unlock coins succeeds", func() {
		lockableAsset = &nexusmock.LockableAssetMock{
			UnlockToFunc: func(ctx sdk.Context, fromAddr sdk.AccAddress) error {
				return nil
			},
		}

		nexusK.NewLockableAssetFunc = func(ctx sdk.Context, ibc nexustypes.IBCKeeper, bank nexustypes.BankKeeper, coin sdk.Coin) (nexus.LockableAsset, error) {
			return lockableAsset, nil
		}

	})

	requestIsMade := When("an execute pending transfer request is made", func() {
		req = types.NewExecutePendingTransfersRequest(rand.AccAddr())
	})

	t.Run("execute pending transfers", func(t *testing.T) {
		givenMsgServer.
			Branch(
				When("no pending transfer", func() {
					nexusK.GetTransfersForChainPaginatedFunc = func(ctx sdk.Context, chain nexus.Chain, state nexus.TransferState, pageRequest *query.PageRequest) ([]nexus.CrossChainTransfer, *query.PageResponse, error) {
						return []nexus.CrossChainTransfer{}, nil, nil
					}
				}).
					When2(requestIsMade).
					Then("do nothing", func(t *testing.T) {
						_, err := server.ExecutePendingTransfers(sdk.WrapSDKContext(ctx), req)

						assert.NoError(t, err)
						assert.Len(t, nexusK.ArchivePendingTransferCalls(), 0)
					}),

				whenHasPendingTransfers.
					When("unlock coins fails", func() {
						lockableAsset = &nexusmock.LockableAssetMock{
							UnlockToFunc: func(ctx sdk.Context, fromAddr sdk.AccAddress) error {
								return fmt.Errorf("failed to unlock coin")
							},
						}
						nexusK.NewLockableAssetFunc = func(ctx sdk.Context, ibc nexustypes.IBCKeeper, bank nexustypes.BankKeeper, coin sdk.Coin) (nexus.LockableAsset, error) {
							return lockableAsset, nil
						}
					}).
					When2(requestIsMade).
					Then("should mark the transfer as failed", func(t *testing.T) {
						_, err := server.ExecutePendingTransfers(sdk.WrapSDKContext(ctx), req)
						assert.NoError(t, err)

						assert.Len(t, nexusK.ArchivePendingTransferCalls(), 0)
						assert.Len(t, nexusK.MarkTransferAsFailedCalls(), 1)
						assert.Len(t, ctx.EventManager().Events(), 0)
					}),

				whenHasPendingTransfers.
					When2(unlocksCoinSucceeds).
					When2(requestIsMade).
					Then("archive the transfer", func(t *testing.T) {
						_, err := server.ExecutePendingTransfers(sdk.WrapSDKContext(ctx), req)
						assert.NoError(t, err)

						assert.Len(t, nexusK.ArchivePendingTransferCalls(), 1)
						assert.Len(t, lockableAsset.UnlockToCalls(), 1)
					}),

				When("has many pending transfers", func() {
					nexusK.GetTransfersForChainPaginatedFunc = func(ctx sdk.Context, chain nexus.Chain, state nexus.TransferState, pageRequest *query.PageRequest) ([]nexus.CrossChainTransfer, *query.PageResponse, error) {
						return slices.Expand(func(int) nexus.CrossChainTransfer {
							return randomTransfer(rand.Denom(3, 10), nexus.ChainName(rand.StrBetween(2, 10)))
						}, int(pageRequest.Limit)), nil, nil
					}
				}).
					When2(unlocksCoinSucceeds).
					When2(requestIsMade).
					Then("mint coin and archive the transfer", func(t *testing.T) {
						transferLimit := int(k.GetTransferLimit(ctx))
						_, err := server.ExecutePendingTransfers(sdk.WrapSDKContext(ctx), req)

						assert.NoError(t, err)
						assert.Len(t, nexusK.ArchivePendingTransferCalls(), transferLimit)
						assert.Len(t, lockableAsset.UnlockToCalls(), transferLimit)
					}),
			).Run(t)
	})
}

func TestHandleMsgRouteIBCTransfers(t *testing.T) {
	var (
		server        types.MsgServiceServer
		k             keeper.Keeper
		nexusK        *mock.NexusMock
		bankK         *mock.BankKeeperMock
		transferK     *mock.IBCTransferKeeperMock
		ctx           sdk.Context
		req           *types.RouteIBCTransfersRequest
		cosmosChains  []types.CosmosChain
		transfersNum  int
		lockableAsset *nexusmock.LockableAssetMock
	)

	givenMsgServer := Given("an axelarnet msg server", func() {
		ctx, k, _, _ = setup(t)
		k.InitGenesis(ctx, types.DefaultGenesisState())
		transfersNum = 0
		cosmosChains = slices.Expand(func(i int) types.CosmosChain {
			return types.CosmosChain{
				Name:       nexus.ChainName(fmt.Sprintf("cosmoschain-%d", i)),
				IBCPath:    fmt.Sprintf("transfer/channel-%d", i),
				AddrPrefix: fmt.Sprintf("cosmos%d", i),
			}
		}, 5)

		slices.ForEach(cosmosChains, func(c types.CosmosChain) {
			funcs.MustNoErr(k.SetCosmosChain(ctx, c))
		})

		nexusK = &mock.NexusMock{
			GetChainFunc: func(_ sdk.Context, chain nexus.ChainName) (nexus.Chain, bool) {
				return nexus.Chain{Name: chain}, true
			},
			GetChainByNativeAssetFunc: func(sdk.Context, string) (nexus.Chain, bool) {
				return nexustestutils.RandomChain(), true
			},
			ArchivePendingTransferFunc: func(sdk.Context, nexus.CrossChainTransfer) {},
		}
		bankK = &mock.BankKeeperMock{}
		transferK = &mock.IBCTransferKeeperMock{}
		ibcK := keeper.NewIBCKeeper(k, transferK)
		server = keeper.NewMsgServerImpl(k, nexusK, bankK, ibcK)
	})

	whenHasPendingTranfers := When("has pending transfers", func() {
		nexusK.GetTransfersForChainPaginatedFunc = func(ctx sdk.Context, chain nexus.Chain, state nexus.TransferState, pageRequest *query.PageRequest) ([]nexus.CrossChainTransfer, *query.PageResponse, error) {
			var transfers []nexus.CrossChainTransfer
			for i := int64(0); i < rand.I64Between(1, 5); i++ {
				chainName := chain.Name
				transfers = append(transfers, randomTransfer(rand.Denom(3, 10), chainName))
			}
			transfersNum += len(transfers)
			return transfers, nil, nil
		}
	})

	requestIsMade := When("a route IBC transfers request is made", func() {
		req = types.NewRouteIBCTransfersRequest(rand.AccAddr())
	})

	doNothing := Then("do nothing", func(t *testing.T) {
		_, err := server.RouteIBCTransfers(sdk.WrapSDKContext(ctx), req)
		assert.NoError(t, err)
		assert.Len(t, bankK.MintCoinsCalls(), 0)
		assert.Len(t, nexusK.ArchivePendingTransferCalls(), 0)
	})

	t.Run("route IBC transfers", func(t *testing.T) {
		givenMsgServer.
			Branch(
				When("dest chain is not found", func() {
					nexusK.GetChainFunc = func(sdk.Context, nexus.ChainName) (nexus.Chain, bool) {
						return nexus.Chain{}, false
					}
				}).
					When2(requestIsMade).
					Then2(doNothing),

				When("dest chain is Axelarnet", func() {
					nexusK.GetChainFunc = func(sdk.Context, nexus.ChainName) (nexus.Chain, bool) {
						return exported.Axelarnet, true
					}
				}).
					When2(requestIsMade).
					Then2(doNothing),

				When("no pending transfer", func() {
					nexusK.GetTransfersForChainPaginatedFunc = func(ctx sdk.Context, chain nexus.Chain, state nexus.TransferState, pageRequest *query.PageRequest) ([]nexus.CrossChainTransfer, *query.PageResponse, error) {
						return []nexus.CrossChainTransfer{}, nil, nil
					}
				}).
					When2(requestIsMade).
					Then2(doNothing),

				whenHasPendingTranfers.
					When2(requestIsMade).
					When("unlock coin succeeds", func() {
						lockableAsset = &nexusmock.LockableAssetMock{
							UnlockToFunc: func(ctx sdk.Context, fromAddr sdk.AccAddress) error {
								return nil
							},
							GetCoinFunc: func(ctx sdk.Context) sdk.Coin {
								return sdk.NewCoin(rand.Denom(3, 10), math.NewInt(1e18))
							},
						}

						nexusK.NewLockableAssetFunc = func(ctx sdk.Context, ibc nexustypes.IBCKeeper, bank nexustypes.BankKeeper, coin sdk.Coin) (nexus.LockableAsset, error) {
							return lockableAsset, nil
						}
					}).
					Then("archive the transfer", func(t *testing.T) {
						_, err := server.RouteIBCTransfers(sdk.WrapSDKContext(ctx), req)

						assert.NoError(t, err)
						assert.Len(t, nexusK.ArchivePendingTransferCalls(), transfersNum, fmt.Sprintf("expected %d got %d", transfersNum, len(nexusK.ArchivePendingTransferCalls())))
						assert.Len(t, lockableAsset.UnlockToCalls(), transfersNum)
					}),
			).Run(t)
	})
}

func TestRetryIBCTransfer(t *testing.T) {
	var (
		server   types.MsgServiceServer
		k        keeper.Keeper
		n        *mock.NexusMock
		b        *mock.BankKeeperMock
		i        *mock.IBCTransferKeeperMock
		channelK *mock.ChannelKeeperMock
		ctx      sdk.Context
		chain    nexus.Chain
		req      *types.RetryIBCTransferRequest
		path     string
		transfer types.IBCTransfer
	)

	givenMessageServer := Given("a message server", func() {
		ctx, k, channelK, _ = setup(t)
		k.InitGenesis(ctx, types.DefaultGenesisState())
		cosmosChain := axelartestutils.RandomCosmosChain()
		chain = nexus.Chain{
			Name:                  cosmosChain.Name,
			SupportsForeignAssets: true,
			Module:                types.ModuleName,
		}
		cosmosChain.Name = chain.Name
		path = cosmosChain.IBCPath
		funcs.MustNoErr(k.SetCosmosChain(ctx, cosmosChain))
		funcs.MustNoErr(k.SetChainByIBCPath(ctx, path, cosmosChain.Name))

		b = &mock.BankKeeperMock{}
		i = &mock.IBCTransferKeeperMock{
			TransferFunc: func(context.Context, *ibctypes.MsgTransfer) (*ibctypes.MsgTransferResponse, error) {
				return nil, nil
			},
		}

		n = &mock.NexusMock{
			GetChainFunc: func(sdk.Context, nexus.ChainName) (nexus.Chain, bool) {
				return chain, true
			},
			IsChainActivatedFunc: func(sdk.Context, nexus.Chain) bool { return true },
			EnqueueForTransferFunc: func(sdk.Context, nexus.CrossChainAddress, sdk.Coin) (nexus.TransferID, error) {
				return nexus.TransferID(rand.I64Between(1, 9999)), nil
			},
			NewLockableAssetFunc: func(ctx sdk.Context, ibc nexustypes.IBCKeeper, bank nexustypes.BankKeeper, coin sdk.Coin) (nexus.LockableAsset, error) {
				lockableAsset := &nexusmock.LockableAssetMock{
					UnlockToFunc: func(ctx sdk.Context, fromAddr sdk.AccAddress) error {
						return nil
					},
				}

				return lockableAsset, nil
			},
		}

		channelK.GetNextSequenceSendFunc = func(sdk.Context, string, string) (uint64, bool) {
			return uint64(rand.I64Between(1, 99999)), true
		}
		channelK.GetChannelClientStateFunc = func(sdk.Context, string, string) (string, ibcclient.ClientState, error) {
			return "07-tendermint-0", axelartestutils.ClientState(), nil
		}

		ibcK := keeper.NewIBCKeeper(k, i)
		server = keeper.NewMsgServerImpl(k, n, b, ibcK)
	})

	requestIsMade := When("a retry failed transfer request is made", func() {
		req = types.NewRetryIBCTransferRequest(
			rand.AccAddr(),
			transfer.ID,
		)
	})

	whenTransferIsFailed := When("transfer is failed", func() {
		transfer = axelartestutils.RandomIBCTransfer()
		transfer.ChannelID = strings.Split(path, "/")[1]
		funcs.MustNoErr(k.EnqueueIBCTransfer(ctx, transfer))
		funcs.MustNoErr(k.SetTransferFailed(ctx, transfer.ID))
	})

	givenMessageServer.
		Branch(
			When("transfer is not found", func() {}).
				When2(requestIsMade).
				Then("should return error", func(t *testing.T) {
					_, err := server.RetryIBCTransfer(sdk.WrapSDKContext(ctx), req)
					assert.Error(t, err)
				}),

			When("transfer is not failed", func() {
				transfer := axelartestutils.RandomIBCTransfer()
				funcs.MustNoErr(k.EnqueueIBCTransfer(ctx, transfer))
				funcs.MustNoErr(k.SetTransferCompleted(ctx, transfer.ID))
			}).
				When2(requestIsMade).
				Then("should return error", func(t *testing.T) {
					_, err := server.RetryIBCTransfer(sdk.WrapSDKContext(ctx), req)
					assert.Error(t, err)
				}),

			whenTransferIsFailed.
				When("chain is not activated", func() {
					n.IsChainActivatedFunc = func(sdk.Context, nexus.Chain) bool { return false }
				}).
				When2(requestIsMade).
				Then("should return error", func(t *testing.T) {
					_, err := server.RetryIBCTransfer(sdk.WrapSDKContext(ctx), req)
					assert.ErrorContains(t, err, "not activated")
				}),

			whenTransferIsFailed.
				When("ibc path matches", func() {}).
				When("send transfer succeeds", func() {}).
				When2(requestIsMade).
				Then("retry succeeds", func(t *testing.T) {
					_, err := server.RetryIBCTransfer(sdk.WrapSDKContext(ctx), req)
					assert.NoError(t, err)
					retiedTransfer, ok := k.GetTransfer(ctx, transfer.ID)
					assert.True(t, ok)
					assert.Equal(t, types.TransferPending, retiedTransfer.Status)
				}),
		).Run(t)

}

func TestAddCosmosBasedChain(t *testing.T) {
	var (
		server   types.MsgServiceServer
		k        keeper.Keeper
		nexusK   *mock.NexusMock
		channelK *mock.ChannelKeeperMock
		ctx      sdk.Context
		req      *types.AddCosmosBasedChainRequest
	)
	repeats := 20

	givenMsgServer := Given("an axelarnet msg server", func() {
		ctx, k, channelK, _ = setup(t)
		k.InitGenesis(ctx, types.DefaultGenesisState())
		channelK.GetChannelFunc = func(_ sdk.Context, port string, channel string) (channeltypes.Channel, bool) {
			if types.NewIBCPath(port, channel) != req.IBCPath {
				return channeltypes.Channel{}, false
			}

			return channeltypes.Channel{State: channeltypes.OPEN}, true
		}
		nexusK = &mock.NexusMock{
			GetChainFunc:              func(ctx sdk.Context, chain nexus.ChainName) (nexus.Chain, bool) { return nexus.Chain{}, false },
			GetChainByNativeAssetFunc: func(ctx sdk.Context, asset string) (nexus.Chain, bool) { return nexus.Chain{}, false },
			SetChainFunc:              func(ctx sdk.Context, chain nexus.Chain) {},
			RegisterAssetFunc: func(ctx sdk.Context, chain nexus.Chain, asset nexus.Asset) error {
				return nil
			},
		}
		ibcK := keeper.NewIBCKeeper(k, &mock.IBCTransferKeeperMock{})
		server = keeper.NewMsgServerImpl(k, nexusK, &mock.BankKeeperMock{}, ibcK)
	})

	addChainRequest := When("an add cosmos based chain request is created", func() {
		req = types.NewAddCosmosBasedChainRequest(
			rand.AccAddr(),
			rand.StrBetween(1, 20),
			rand.StrBetween(1, 10),
			slices.Expand(func(idx int) nexus.Asset { return nexus.NewAsset(rand.Denom(3, 10), true) }, int(rand.I64Between(0, 5))),
			axelartestutils.RandomIBCPath(),
		)
	})

	requestFails := func(msg string) ThenStatement {
		return Then("add cosmos chain request fails", func(t *testing.T) {
			_, err := server.AddCosmosBasedChain(sdk.WrapSDKContext(ctx), req)
			assert.ErrorContains(t, err, msg)
		})
	}

	validationFails := func(msg string) ThenStatement {
		return Then("add cosmos chain validation fails", func(t *testing.T) {
			err := req.ValidateBasic()
			assert.ErrorContains(t, err, msg)
		})
	}

	givenMsgServer.
		When2(addChainRequest).
		Branch(
			When("chain name is invalid", func() {
				req.CosmosChain = "invalid_name"
			}).
				Then2(validationFails("invalid cosmos chain name")),

			When("invalid addr prefix", func() {
				req.AddrPrefix = "invalid_prefix"
			}).
				Then2(validationFails("invalid address prefix")),

			When("invalid asset denom", func() {
				req.NativeAssets = []nexus.Asset{{Denom: "invalid@denom", IsNativeAsset: true}}
			}).
				Then2(validationFails("invalid denomination")),

			When("duplicate assets", func() {
				asset := nexus.Asset{Denom: rand.Denom(3, 10), IsNativeAsset: true}
				req.NativeAssets = []nexus.Asset{asset, asset}
			}).
				Then2(validationFails("duplicate asset")),

			When("invalid ibc path", func() {
				req.IBCPath = "invalid path"
			}).Then2(validationFails("invalid IBC path")),

			When("non native asset", func() {
				req.NativeAssets = []nexus.Asset{{Denom: rand.Denom(3, 10), IsNativeAsset: false}}
			}).
				Then2(validationFails("is not specified as a native asset")),
		).
		Run(t, repeats)

	givenMsgServer.
		When2(addChainRequest).
		Branch(
			When("chain is already registered", func() {
				nexusK.GetChainFunc = func(_ sdk.Context, chain nexus.ChainName) (nexus.Chain, bool) {
					return nexus.Chain{
						Name:                  chain,
						SupportsForeignAssets: true,
						Module:                rand.Str(10),
					}, true
				}
			}).
				Then2(requestFails("already registered")),

			When("asset is already registered", func() {
				req.NativeAssets = []nexus.Asset{{Denom: rand.Denom(3, 10), IsNativeAsset: true}}
				nexusK.RegisterAssetFunc = func(ctx sdk.Context, chain nexus.Chain, asset nexus.Asset) error {
					return fmt.Errorf("asset already registered")
				}
			}).
				Then2(requestFails("asset already registered")),

			When("the channel does not exist yet", func() {
				channelK.GetChannelFunc = func(sdk.Context, string, string) (channeltypes.Channel, bool) {
					return channeltypes.Channel{}, false
				}
			}).
				Then2(requestFails("does not exist")),

			When("the channel is not open", func() {
				channelK.GetChannelFunc = func(sdk.Context, string, string) (channeltypes.Channel, bool) {
					return channeltypes.Channel{State: channeltypes.INIT}, true
				}
			}).
				Then2(requestFails("expected STATE_OPEN")),

			When("the channel is on a port other than transfer", func() {
				req.IBCPath = types.NewIBCPath("wasm."+rand.AccAddr().String(), axelartestutils.RandomChannel())
			}).
				Then2(requestFails("must use port transfer")),
		).
		Run(t, repeats)

	givenMsgServer.
		When2(addChainRequest).
		Then("chain is added", func(t *testing.T) {
			_, err := server.AddCosmosBasedChain(sdk.WrapSDKContext(ctx), req)
			assert.NoError(t, err)

			chain, ok := k.GetCosmosChainByName(ctx, req.CosmosChain)
			assert.True(t, ok)
			assert.Equal(t, req.CosmosChain, chain.Name)
			assert.Equal(t, req.AddrPrefix, chain.AddrPrefix)

			// the channel named by the request's IBC path was the one looked up
			calls := channelK.GetChannelCalls()
			assert.Len(t, calls, 1)
			assert.Equal(t, ibctypes.PortID, calls[0].SrcPort)
			assert.Equal(t, req.IBCPath, types.NewIBCPath(calls[0].SrcPort, calls[0].SrcChan))
		}).
		Run(t, repeats)
}

func TestRouteMessage(t *testing.T) {
	var (
		server types.MsgServiceServer
		nexusK *mock.NexusMock
		ctx    sdk.Context
	)

	req := types.RouteMessageRequest{
		ID:         rand.Str(10),
		Sender:     rand.AccAddr().String(),
		Feegranter: rand.AccAddr(),
		Payload:    rand.BytesBetween(5, 100),
	}

	givenMsgServer := Given("an axelarnet msg server", func() {
		c, k, _, _ := setup(t)
		ctx = c

		nexusK = &mock.NexusMock{}
		ibcK := keeper.NewIBCKeeper(k, &mock.IBCTransferKeeperMock{})
		bankK := &mock.BankKeeperMock{}
		server = keeper.NewMsgServerImpl(k, nexusK, bankK, ibcK)
	})

	givenMsgServer.
		When("route message successfully", func() {
			nexusK.RouteMessageFunc = func(_ sdk.Context, _ string, _ ...nexus.RoutingContext) error { return nil }
		}).
		Then("should route the correct message", func(t *testing.T) {
			_, err := server.RouteMessage(sdk.WrapSDKContext(ctx), &req)

			assert.NoError(t, err)
			assert.Len(t, nexusK.RouteMessageCalls(), 1)
			assert.Equal(t, nexusK.RouteMessageCalls()[0].RoutingCtx[0].Sender.String(), req.Sender)
			assert.Equal(t, nexusK.RouteMessageCalls()[0].RoutingCtx[0].FeeGranter, req.Feegranter)
			assert.Equal(t, nexusK.RouteMessageCalls()[0].RoutingCtx[0].Payload, req.Payload)
			assert.Equal(t, nexusK.RouteMessageCalls()[0].ID, req.ID)
		}).
		Run(t)
}

func TestUpdateParams(t *testing.T) {
	ctx, k, _, _ := setup(t)
	k.InitGenesis(ctx, types.DefaultGenesisState())
	ibcK := keeper.NewIBCKeeper(k, &mock.IBCTransferKeeperMock{})
	server := keeper.NewMsgServerImpl(k, &mock.NexusMock{}, &mock.BankKeeperMock{}, ibcK)

	params := types.DefaultParams()
	params.TransferLimit = params.TransferLimit + 1
	params.EndBlockerLimit = params.EndBlockerLimit + 1

	_, err := server.UpdateParams(ctx, &types.UpdateParamsRequest{Authority: rand.AccAddr().String(), Params: params})
	assert.NoError(t, err)
	got := k.GetParams(ctx)
	assert.Equal(t, params, got)
}

// When an IBC transfer fails during EndBlocker (before the IBC packet is sent),
// tokens should be re-locked to escrow.
func TestEndBlocker_FailedTransferBreaksRetry(t *testing.T) {
	ctx, k, channelK, _ := setup(t)
	k.InitGenesis(ctx, types.DefaultGenesisState())

	channelK.GetNextSequenceSendFunc = func(sdk.Context, string, string) (uint64, bool) {
		return uint64(rand.I64Between(1, 99999)), true
	}
	channelK.GetChannelClientStateFunc = func(sdk.Context, string, string) (string, ibcclient.ClientState, error) {
		return "07-tendermint-0", axelartestutils.ClientState(), nil
	}

	cosmosChain := types.CosmosChain{
		Name:       nexus.ChainName("testchain"),
		IBCPath:    "transfer/channel-0",
		AddrPrefix: "cosmos",
	}
	funcs.MustNoErr(k.SetCosmosChain(ctx, cosmosChain))
	funcs.MustNoErr(k.SetChainByIBCPath(ctx, cosmosChain.IBCPath, cosmosChain.Name))

	tokensInEscrow := true
	transferAmount := sdk.NewInt64Coin("test-token", 1000000)
	testTransferID := nexus.TransferID(12345)

	lockableAsset := &nexusmock.LockableAssetMock{
		UnlockToFunc: func(ctx sdk.Context, toAddr sdk.AccAddress) error {
			if !tokensInEscrow {
				return fmt.Errorf("insufficient funds: tokens are not in escrow")
			}
			tokensInEscrow = false
			return nil
		},
		LockFromFunc: func(ctx sdk.Context, fromAddr sdk.AccAddress) error {
			if tokensInEscrow {
				return fmt.Errorf("tokens already in escrow")
			}
			tokensInEscrow = true
			return nil
		},
		GetCoinFunc: func(ctx sdk.Context) sdk.Coin {
			return transferAmount
		},
		GetAssetFunc: func() sdk.Coin {
			return transferAmount
		},
	}

	nexusK := &mock.NexusMock{
		GetChainFunc: func(_ sdk.Context, chain nexus.ChainName) (nexus.Chain, bool) {
			return nexus.Chain{Name: chain, Module: types.ModuleName}, true
		},
		GetChainByNativeAssetFunc: func(sdk.Context, string) (nexus.Chain, bool) {
			return nexus.Chain{Name: "external"}, true
		},
		IsChainActivatedFunc:       func(sdk.Context, nexus.Chain) bool { return true },
		ArchivePendingTransferFunc: func(sdk.Context, nexus.CrossChainTransfer) {},
		NewLockableAssetFunc: func(ctx sdk.Context, ibc nexustypes.IBCKeeper, bank nexustypes.BankKeeper, coin sdk.Coin) (nexus.LockableAsset, error) {
			return lockableAsset, nil
		},
		GetTransfersForChainPaginatedFunc: func(ctx sdk.Context, chain nexus.Chain, state nexus.TransferState, pageRequest *query.PageRequest) ([]nexus.CrossChainTransfer, *query.PageResponse, error) {
			if state != nexus.Pending {
				return nil, nil, nil
			}
			return []nexus.CrossChainTransfer{
				{
					ID: testTransferID,
					Recipient: nexus.CrossChainAddress{
						Chain:   chain,
						Address: rand.AccAddr().String(),
					},
					Asset: transferAmount,
				},
			}, nil, nil
		},
	}

	bankK := &mock.BankKeeperMock{}

	ibcShouldFail := true
	transferK := &mock.IBCTransferKeeperMock{
		TransferFunc: func(context.Context, *ibctypes.MsgTransfer) (*ibctypes.MsgTransferResponse, error) {
			if ibcShouldFail {
				return nil, fmt.Errorf("IBC transfer failed: light client expired")
			}
			return &ibctypes.MsgTransferResponse{Sequence: 1}, nil
		},
	}

	ibcK := keeper.NewIBCKeeper(k, transferK)
	server := keeper.NewMsgServerImpl(k, nexusK, bankK, ibcK)

	_, err := server.RouteIBCTransfers(sdk.WrapSDKContext(ctx), types.NewRouteIBCTransfersRequest(rand.AccAddr()))
	assert.NoError(t, err)
	assert.False(t, tokensInEscrow, "tokens should be in AxelarIBCAccount after RouteIBCTransfers")
	assert.Equal(t, 1, len(lockableAsset.UnlockToCalls()), "UnlockTo should be called once")

	_, err = axelarnet.EndBlocker(ctx, k, ibcK, nexusK, bankK)
	assert.NoError(t, err)

	ibcShouldFail = false
	retryReq := types.NewRetryIBCTransferRequest(rand.AccAddr(), testTransferID)
	_, err = server.RetryIBCTransfer(sdk.WrapSDKContext(ctx), retryReq)

	assert.NoError(t, err, "RetryIBCTransfer should succeed")
}

func randomTransfer(asset string, chain nexus.ChainName) nexus.CrossChainTransfer {
	hash := sha256.Sum256(rand.BytesBetween(20, 50))
	ranAddr := sdk.AccAddress(hash[:20]).String()

	return nexus.NewPendingCrossChainTransfer(
		mathRand.Uint64(),
		nexus.CrossChainAddress{
			Chain: nexus.Chain{
				Name:                  chain,
				SupportsForeignAssets: true,
				Module:                rand.Str(10),
			},
			Address: ranAddr,
		},
		sdk.NewInt64Coin(asset, rand.I64Between(1, 10000000000)),
	)
}
