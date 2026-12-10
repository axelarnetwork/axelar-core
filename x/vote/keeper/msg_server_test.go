package keeper_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"cosmossdk.io/log"
	"cosmossdk.io/math"
	store "cosmossdk.io/store/types"
	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	paramstypes "github.com/cosmos/cosmos-sdk/x/params/types"
	"github.com/cosmos/gogoproto/proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appParams "github.com/axelarnetwork/axelar-core/app/params"
	"github.com/axelarnetwork/axelar-core/testutils/fake"
	"github.com/axelarnetwork/axelar-core/testutils/rand"
	"github.com/axelarnetwork/axelar-core/utils"
	evmtypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	snapshot "github.com/axelarnetwork/axelar-core/x/snapshot/exported"
	"github.com/axelarnetwork/axelar-core/x/vote/exported"
	exportedMock "github.com/axelarnetwork/axelar-core/x/vote/exported/mock"
	"github.com/axelarnetwork/axelar-core/x/vote/keeper"
	"github.com/axelarnetwork/axelar-core/x/vote/types"
	"github.com/axelarnetwork/axelar-core/x/vote/types/mock"
)

func TestMsgServer_UpdateParams(t *testing.T) {
	enc := appParams.MakeEncodingConfig()
	subspace := paramstypes.NewSubspace(enc.Codec, enc.Amino, store.NewKVStoreKey("voteParams"), store.NewKVStoreKey("tvoteParams"), "vote")
	k := keeper.NewKeeper(enc.Codec, store.NewKVStoreKey(types.StoreKey), subspace, &mock.SnapshotterMock{}, &mock.StakingKeeperMock{}, &mock.RewarderMock{})
	ctx := sdk.NewContext(fake.NewMultiStore(), sdk.Context{}.BlockHeader(), false, log.NewTestLogger(t))
	server := keeper.NewMsgServerImpl(k, fakeUpgradeKeeper{})

	p := types.DefaultParams()
	p.EndBlockerLimit = p.EndBlockerLimit + 1
	_, err := server.UpdateParams(ctx, &types.UpdateParamsRequest{Authority: rand.AccAddr().String(), Params: p})
	assert.NoError(t, err)
	got := k.GetParams(ctx)
	assert.Equal(t, p, got)
}

func TestMsgServer_VoteGracePeriod(t *testing.T) {
	// Setup encoding and keeper
	enc := appParams.MakeEncodingConfig()
	types.RegisterLegacyAminoCodec(enc.Amino)
	types.RegisterInterfaces(enc.InterfaceRegistry)
	enc.InterfaceRegistry.RegisterImplementations((*codec.ProtoMarshaler)(nil), &evmtypes.VoteEvents{})
	subspace := paramstypes.NewSubspace(enc.Codec, enc.Amino, store.NewKVStoreKey("voteParams"), store.NewKVStoreKey("tvoteParams"), "vote")

	// Create voters
	voter1Proxy, voter2Proxy, voter3Proxy := rand.AccAddr(), rand.AccAddr(), rand.AccAddr()
	voter1Val, voter2Val, voter3Val := rand.ValAddr(), rand.ValAddr(), rand.ValAddr()

	// Mock snapshotter to return validator addresses for proxies
	snapshotter := &mock.SnapshotterMock{
		GetOperatorFunc: func(ctx sdk.Context, proxy sdk.AccAddress) sdk.ValAddress {
			switch proxy.String() {
			case voter1Proxy.String():
				return voter1Val
			case voter2Proxy.String():
				return voter2Val
			case voter3Proxy.String():
				return voter3Val
			}
			return nil
		},
	}

	k := keeper.NewKeeper(enc.Codec, store.NewKVStoreKey(types.StoreKey), subspace, snapshotter, &mock.StakingKeeperMock{}, &mock.RewarderMock{})

	// Register a mock vote handler for test-module
	voteHandler := &exportedMock.VoteHandlerMock{
		IsFalsyResultFunc:       func(codec.ProtoMarshaler) bool { return false },
		HandleResultFunc:        func(sdk.Context, exported.Poll) error { return nil },
		HandleExpiredPollFunc:   func(sdk.Context, exported.Poll) error { return nil },
		HandleFailedPollFunc:    func(sdk.Context, exported.Poll) error { return nil },
		HandleCompletedPollFunc: func(sdk.Context, exported.Poll) error { return nil },
	}
	k.SetVoteRouter(types.NewRouter().AddHandler("test-module", voteHandler))

	ctx := sdk.NewContext(fake.NewMultiStore(), sdk.Context{}.BlockHeader(), false, log.NewTestLogger(t)).WithBlockHeight(100)
	k.SetParams(ctx, types.DefaultParams())
	server := keeper.NewMsgServerImpl(k, fakeUpgradeKeeper{})

	// Create a poll with voters
	participants := []snapshot.Participant{
		snapshot.NewParticipant(voter1Val, math.NewUint(100)),
		snapshot.NewParticipant(voter2Val, math.NewUint(100)),
		snapshot.NewParticipant(voter3Val, math.NewUint(100)),
	}
	pollBuilder := exported.NewPollBuilder(
		"test-module",
		utils.NewThreshold(51, 100), // 51% threshold
		snapshot.NewSnapshot(time.Now(), 1, participants, math.NewUint(300)),
		ctx.BlockHeight()+100, // expires at block 200
	).GracePeriod(1) // 1 block grace period

	pollID, err := k.InitializePoll(ctx, pollBuilder)
	assert.NoError(t, err)

	voteData := &evmtypes.VoteEvents{Events: []evmtypes.Event{{}}}

	// Voter1 votes
	_, err = server.Vote(ctx, types.NewVoteRequest(voter1Proxy, pollID, voteData))
	assert.NoError(t, err)

	// Voter2 votes - this should complete the poll (2/3 = 66% > 51% threshold)
	_, err = server.Vote(ctx, types.NewVoteRequest(voter2Proxy, pollID, voteData))
	assert.NoError(t, err)

	// Verify poll is completed
	poll, ok := k.GetPoll(ctx, pollID)
	assert.True(t, ok)
	assert.Equal(t, exported.Completed, poll.GetState())

	// Voter3 votes after grace period (block 100 + 2 = 102, grace period ends at 101)
	ctx = ctx.WithBlockHeight(102)

	_, err = server.Vote(ctx, types.NewVoteRequest(voter3Proxy, pollID, voteData))
	assert.ErrorContains(t, err, "poll completed")
}

func TestMsgServer_VoteFailedPoll(t *testing.T) {
	enc := appParams.MakeEncodingConfig()
	types.RegisterLegacyAminoCodec(enc.Amino)
	types.RegisterInterfaces(enc.InterfaceRegistry)
	enc.InterfaceRegistry.RegisterImplementations((*codec.ProtoMarshaler)(nil), &evmtypes.VoteEvents{})
	subspace := paramstypes.NewSubspace(enc.Codec, enc.Amino, store.NewKVStoreKey("voteParams"), store.NewKVStoreKey("tvoteParams"), "vote")

	voter1Proxy, voter2Proxy, voter3Proxy, voter4Proxy := rand.AccAddr(), rand.AccAddr(), rand.AccAddr(), rand.AccAddr()
	voter1Val, voter2Val, voter3Val, voter4Val := rand.ValAddr(), rand.ValAddr(), rand.ValAddr(), rand.ValAddr()

	snapshotter := &mock.SnapshotterMock{
		GetOperatorFunc: func(ctx sdk.Context, proxy sdk.AccAddress) sdk.ValAddress {
			switch proxy.String() {
			case voter1Proxy.String():
				return voter1Val
			case voter2Proxy.String():
				return voter2Val
			case voter3Proxy.String():
				return voter3Val
			case voter4Proxy.String():
				return voter4Val
			}
			return nil
		},
	}

	k := keeper.NewKeeper(enc.Codec, store.NewKVStoreKey(types.StoreKey), subspace, snapshotter, &mock.StakingKeeperMock{}, &mock.RewarderMock{})

	voteHandler := &exportedMock.VoteHandlerMock{
		IsFalsyResultFunc:       func(codec.ProtoMarshaler) bool { return false },
		HandleResultFunc:        func(sdk.Context, exported.Poll) error { return nil },
		HandleExpiredPollFunc:   func(sdk.Context, exported.Poll) error { return nil },
		HandleFailedPollFunc:    func(sdk.Context, exported.Poll) error { return nil },
		HandleCompletedPollFunc: func(sdk.Context, exported.Poll) error { return nil },
	}
	k.SetVoteRouter(types.NewRouter().AddHandler("test-module", voteHandler))

	ctx := sdk.NewContext(fake.NewMultiStore(), sdk.Context{}.BlockHeader(), false, log.NewTestLogger(t)).WithBlockHeight(100)
	k.SetParams(ctx, types.DefaultParams())
	server := keeper.NewMsgServerImpl(k, fakeUpgradeKeeper{})

	participants := []snapshot.Participant{
		snapshot.NewParticipant(voter1Val, math.NewUint(100)),
		snapshot.NewParticipant(voter2Val, math.NewUint(100)),
		snapshot.NewParticipant(voter3Val, math.NewUint(100)),
		snapshot.NewParticipant(voter4Val, math.NewUint(100)),
	}
	pollBuilder := exported.NewPollBuilder(
		"test-module",
		utils.NewThreshold(51, 100),
		snapshot.NewSnapshot(time.Now(), 1, participants, math.NewUint(400)),
		ctx.BlockHeight()+100,
	).GracePeriod(1)

	pollID, err := k.InitializePoll(ctx, pollBuilder)
	assert.NoError(t, err)

	_, err = server.Vote(ctx, types.NewVoteRequest(voter1Proxy, pollID, &evmtypes.VoteEvents{Events: []evmtypes.Event{{}}}))
	assert.NoError(t, err)

	_, err = server.Vote(ctx, types.NewVoteRequest(voter2Proxy, pollID, &evmtypes.VoteEvents{Events: []evmtypes.Event{{}, {}}}))
	assert.NoError(t, err)

	_, err = server.Vote(ctx, types.NewVoteRequest(voter3Proxy, pollID, &evmtypes.VoteEvents{Events: []evmtypes.Event{{}, {}, {}}}))
	assert.NoError(t, err)

	poll, ok := k.GetPoll(ctx, pollID)
	assert.True(t, ok)
	assert.Equal(t, exported.Failed, poll.GetState())

	_, err = server.Vote(ctx, types.NewVoteRequest(voter4Proxy, pollID, &evmtypes.VoteEvents{Events: []evmtypes.Event{{}}}))
	assert.ErrorContains(t, err, "poll failed")
}

// completePollWithFailingHandler lets two voters complete a poll whose vote handler fails with an error text that
// differs between nodes, and returns the context of the completing vote and its response
func completePollWithFailingHandler(t *testing.T, chainID string, upgradeKeeper utils.Release162UpgradeKeeper) (sdk.Context, *types.VoteResponse, exported.PollID) {
	enc := appParams.MakeEncodingConfig()
	types.RegisterLegacyAminoCodec(enc.Amino)
	types.RegisterInterfaces(enc.InterfaceRegistry)
	enc.InterfaceRegistry.RegisterImplementations((*codec.ProtoMarshaler)(nil), &evmtypes.VoteEvents{})
	subspace := paramstypes.NewSubspace(enc.Codec, enc.Amino, store.NewKVStoreKey("voteParams"), store.NewKVStoreKey("tvoteParams"), "vote")

	voter1Proxy, voter2Proxy := rand.AccAddr(), rand.AccAddr()
	voter1Val, voter2Val := rand.ValAddr(), rand.ValAddr()
	snapshotter := &mock.SnapshotterMock{
		GetOperatorFunc: func(ctx sdk.Context, proxy sdk.AccAddress) sdk.ValAddress {
			switch proxy.String() {
			case voter1Proxy.String():
				return voter1Val
			case voter2Proxy.String():
				return voter2Val
			}
			return nil
		},
	}

	k := keeper.NewKeeper(enc.Codec, store.NewKVStoreKey(types.StoreKey), subspace, snapshotter, &mock.StakingKeeperMock{}, &mock.RewarderMock{})

	// the error text holds the address of a fresh allocation, so it differs between nodes
	k.SetVoteRouter(types.NewRouter().AddHandler("test-module", &exportedMock.VoteHandlerMock{
		IsFalsyResultFunc: func(codec.ProtoMarshaler) bool { return false },
		HandleResultFunc: func(sdk.Context, exported.Poll) error {
			return fmt.Errorf("event %p is already confirmed", new(int))
		},
	}))

	ctx := sdk.NewContext(fake.NewMultiStore(), sdk.Context{}.BlockHeader(), false, log.NewTestLogger(t)).WithBlockHeight(100).WithChainID(chainID)
	k.SetParams(ctx, types.DefaultParams())
	server := keeper.NewMsgServerImpl(k, upgradeKeeper)

	participants := []snapshot.Participant{
		snapshot.NewParticipant(voter1Val, math.NewUint(100)),
		snapshot.NewParticipant(voter2Val, math.NewUint(100)),
	}
	pollID, err := k.InitializePoll(ctx, exported.NewPollBuilder(
		"test-module",
		utils.NewThreshold(51, 100),
		snapshot.NewSnapshot(time.Now(), 1, participants, math.NewUint(200)),
		ctx.BlockHeight()+100,
	))
	require.NoError(t, err)

	voteData := &evmtypes.VoteEvents{Events: []evmtypes.Event{{}}}
	_, err = server.Vote(ctx, types.NewVoteRequest(voter1Proxy, pollID, voteData))
	require.NoError(t, err)

	// the second vote completes the poll and the handler fails
	ctx = ctx.WithEventManager(sdk.NewEventManager())
	res, err := server.Vote(ctx, types.NewVoteRequest(voter2Proxy, pollID, voteData))
	require.NoError(t, err)

	return ctx, res, pollID
}

func voteHandlerFailedEvents(t *testing.T, ctx sdk.Context) []*types.VoteHandlerFailed {
	var failed []*types.VoteHandlerFailed
	for _, e := range ctx.EventManager().Events() {
		if e.Type != proto.MessageName(&types.VoteHandlerFailed{}) {
			continue
		}
		msg, err := sdk.ParseTypedEvent(abci.Event(e))
		require.NoError(t, err)
		failed = append(failed, msg.(*types.VoteHandlerFailed))
	}
	return failed
}

func TestMsgServer_VoteHandlerFails(t *testing.T) {
	ctx, res, pollID := completePollWithFailingHandler(t, "axelar-dojo-1", fakeUpgradeKeeper{})

	// the response is hashed, so it only carries the code
	assert.Equal(t, "vote handler failed: codespace: undefined, code: 1", res.Log)

	// the full error text is still available off the consensus path
	failed := voteHandlerFailedEvents(t, ctx)
	require.Len(t, failed, 1)
	assert.Equal(t, "test-module", failed[0].Module)
	assert.Equal(t, pollID.String(), failed[0].Poll)
	assert.Contains(t, failed[0].Error, "is already confirmed")
	assert.Contains(t, failed[0].Error, "0x")
}

func TestMsgServer_VoteHandlerFails_LegacyResponses(t *testing.T) {
	ctx, res, _ := completePollWithFailingHandler(t, legacyChainID, legacyUpgrades)

	// chains that ran a release with the legacy response keep it, so their blocks can still be replayed
	assert.Regexp(t, `^vote handler failed event 0x[0-9a-f]+ is already confirmed$`, res.Log)
	assert.Empty(t, voteHandlerFailedEvents(t, ctx))
}

// fakeUpgradeKeeper returns the given done upgrade heights
type fakeUpgradeKeeper map[string]int64

func (f fakeUpgradeKeeper) GetDoneHeight(_ context.Context, name string) (int64, error) {
	return f[name], nil
}

// legacyChainID ran the v1.6 upgrade with v1.6.0/v1.6.1 and has not executed v1.6.2, so it keeps the legacy responses
const legacyChainID = "devnet-amplifier"

var legacyUpgrades = fakeUpgradeKeeper{"v1.6": 31_928_475}
