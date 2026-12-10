//go:build recoverylock_test

package recoverylock_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	coreaddress "cosmossdk.io/core/address"
	"cosmossdk.io/log"
	sdkmath "cosmossdk.io/math"
	"cosmossdk.io/x/feegrant"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/CosmWasm/wasmd/x/wasm"
	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	abci "github.com/cometbft/cometbft/abci/types"
	cmttypes "github.com/cometbft/cometbft/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	clienttx "github.com/cosmos/cosmos-sdk/client/tx"
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	"github.com/cosmos/cosmos-sdk/testutil/mock"
	simtestutil "github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	"github.com/cosmos/cosmos-sdk/version"
	authcodec "github.com/cosmos/cosmos-sdk/x/auth/codec"
	authkeeper "github.com/cosmos/cosmos-sdk/x/auth/keeper"
	authsigning "github.com/cosmos/cosmos-sdk/x/auth/signing"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	vestingtypes "github.com/cosmos/cosmos-sdk/x/auth/vesting/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	authzkeeper "github.com/cosmos/cosmos-sdk/x/authz/keeper"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	distrkeeper "github.com/cosmos/cosmos-sdk/x/distribution/keeper"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	govv1beta1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1beta1"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	slashingtypes "github.com/cosmos/cosmos-sdk/x/slashing/types"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	ibctransferkeeper "github.com/cosmos/ibc-go/v10/modules/apps/transfer/keeper"
	transfertypes "github.com/cosmos/ibc-go/v10/modules/apps/transfer/types"
	clienttypes "github.com/cosmos/ibc-go/v10/modules/core/02-client/types"
	channelv1 "github.com/cosmos/ibc-go/v10/modules/core/04-channel/types"
	channelv2 "github.com/cosmos/ibc-go/v10/modules/core/04-channel/v2/types"
	"github.com/stretchr/testify/require"

	"github.com/axelarnetwork/axelar-core/app"
	"github.com/axelarnetwork/axelar-core/app/recoverylock"
	auxiliarytypes "github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	axelarnettypes "github.com/axelarnetwork/axelar-core/x/axelarnet/types"
	evmtypes "github.com/axelarnetwork/axelar-core/x/evm/types"
	feepolicytypes "github.com/axelarnetwork/axelar-core/x/feepolicy/types"
	multisigtypes "github.com/axelarnetwork/axelar-core/x/multisig/types"
	nexustypes "github.com/axelarnetwork/axelar-core/x/nexus/types"
	permissiontypes "github.com/axelarnetwork/axelar-core/x/permission/types"
	rewardtypes "github.com/axelarnetwork/axelar-core/x/reward/types"
	snapshottypes "github.com/axelarnetwork/axelar-core/x/snapshot/types"
	votetypes "github.com/axelarnetwork/axelar-core/x/vote/types"
)

const (
	lockHeight = 20
	lockDenom  = "uaxl"
)

func init() {
	version.Version = "v1.6.3"
	config := sdk.GetConfig()
	config.SetBech32PrefixForAccount(app.AccountAddressPrefix, app.AccountPubKeyPrefix)
	config.SetBech32PrefixForValidator(app.ValidatorAddressPrefix, app.ValidatorPubKeyPrefix)
	config.SetBech32PrefixForConsensusNode(app.ConsNodeAddressPrefix, app.ConsNodePubKeyPrefix)
}

// useLockTestConfig enables the lock with the test values in
// recoverylock/testdata for apps and configs built during the test.
func useLockTestConfig(t testing.TB) {
	t.Helper()
	listed, err := os.ReadFile("testdata/listed.txt")
	require.NoError(t, err)
	params, err := os.ReadFile("testdata/params.json")
	require.NoError(t, err)
	t.Cleanup(recoverylock.UseTestConfig(listed, params))
}

// newLockTestApp builds the app as mainnet runs it (CosmWasm on, IBC hooks
// off) and initializes a chain with one validator and the default genesis of
// every module, with uaxl as the bond denom.
func newLockTestApp(t testing.TB) *app.AxelarApp {
	t.Helper()
	prevWasm, prevHooks, prevDenom := app.WasmEnabled, app.IBCWasmHooksEnabled, sdk.DefaultBondDenom
	app.WasmEnabled, app.IBCWasmHooksEnabled, sdk.DefaultBondDenom = "true", "false", lockDenom
	t.Cleanup(func() {
		app.WasmEnabled, app.IBCWasmHooksEnabled, sdk.DefaultBondDenom = prevWasm, prevHooks, prevDenom
	})

	encCfg := app.MakeEncodingConfig()
	a := app.NewAxelarApp(log.NewNopLogger(), dbm.NewMemDB(), nil, true, encCfg,
		simtestutil.AppOptionsMap{flags.FlagHome: t.TempDir()}, []wasm.Option{}, baseapp.SetChainID("lockdev-1"))

	pubKey, err := mock.NewPV().GetPubKey()
	require.NoError(t, err)
	valSet := cmttypes.NewValidatorSet([]*cmttypes.Validator{cmttypes.NewValidator(pubKey, 1)})
	genesisKey := placeholderKey("recoverylock-genesis-delegator")
	genesisAcc := authtypes.NewBaseAccount(sdk.AccAddress(genesisKey.PubKey().Address()), genesisKey.PubKey(), 0, 0)
	balance := banktypes.Balance{Address: genesisAcc.GetAddress().String(), Coins: lockCoins(100_000_000_000_000)}
	genesis, err := simtestutil.GenesisStateWithValSet(encCfg.Codec, app.GetModuleBasics().DefaultGenesis(encCfg.Codec), valSet, []authtypes.GenesisAccount{genesisAcc}, balance)
	require.NoError(t, err)
	stateBytes, err := json.Marshal(genesis)
	require.NoError(t, err)
	_, err = a.InitChain(&abci.RequestInitChain{
		ChainId:         "lockdev-1",
		InitialHeight:   1,
		Time:            time.Unix(1_750_000_000, 0),
		AppStateBytes:   stateBytes,
		ConsensusParams: simtestutil.DefaultConsensusParams,
	})
	require.NoError(t, err)
	return a
}

func lockTestCtx(a *app.AxelarApp, height int64) sdk.Context {
	return a.NewContext(false).WithBlockHeight(height).WithBlockTime(time.Unix(1_750_000_000, 0)).WithChainID("lockdev-1")
}

// TestRecoveryLockDisabledByDefault checks that the fixture chain requires an explicit test manifest.
func TestRecoveryLockDisabledByDefault(t *testing.T) {
	require.Equal(t, app.AccountAddressPrefix, recoverylock.AddressPrefix)
	a := newLockTestApp(t)
	require.Nil(t, a.RecoveryLock)
}

func placeholderKey(seed string) *secp256k1.PrivKey {
	digest := sha256.Sum256([]byte(seed))
	return &secp256k1.PrivKey{Key: digest[:]}
}

func placeholderAddress(seed string) sdk.AccAddress {
	return sdk.AccAddress(placeholderKey(seed).PubKey().Address())
}

type withdrawStore struct {
	addr           sdk.AccAddress
	reads, deletes int
}

func (d *withdrawStore) GetDelegatorWithdrawAddr(_ context.Context, wallet sdk.AccAddress) (sdk.AccAddress, error) {
	d.reads++
	if d.addr == nil {
		return wallet, nil
	}
	return d.addr, nil
}

func (d *withdrawStore) DeleteDelegatorWithdrawAddr(_ context.Context, _, _ sdk.AccAddress) error {
	d.deletes++
	d.addr = nil
	return nil
}

type lockFixture struct {
	lock                           *recoverylock.Lock
	txConfig                       client.TxConfig
	ctx                            sdk.Context
	withdraw                       *withdrawStore
	wallet, recovery, payer, other sdk.AccAddress
	ac                             coreaddress.Codec
}

func newLockFixture(t *testing.T) lockFixture {
	t.Helper()
	enc := app.MakeEncodingConfig()
	ac := authcodec.NewBech32Codec(app.AccountAddressPrefix)
	useLockTestConfig(t)
	cfg := recoverylock.MustConfig("lockdev-1", ac, nil, nil)
	withdraw := &withdrawStore{}
	return lockFixture{
		lock:     recoverylock.New(cfg, enc.Codec, ac, withdraw, func() int64 { return lockHeight - 1 }),
		txConfig: enc.TxConfig,
		ctx:      sdk.Context{}.WithContext(context.Background()).WithChainID("lockdev-1").WithBlockHeight(lockHeight).WithBlockTime(time.Unix(1_750_000_000, 0)),
		withdraw: withdraw,
		wallet:   placeholderAddress("recoverylock-test-listed-0"),
		recovery: placeholderAddress("recoverylock-test-recovery"),
		payer:    placeholderAddress("recoverylock-test-fee-payer-0"),
		other:    placeholderAddress("recoverylock-unlisted"),
		ac:       ac,
	}
}

func (f lockFixture) acc(t *testing.T, a sdk.AccAddress) string {
	t.Helper()
	s, err := f.ac.BytesToString(a)
	require.NoError(t, err)
	return s
}

func lockCoins(amount int64) sdk.Coins {
	return sdk.NewCoins(sdk.NewInt64Coin(lockDenom, amount))
}

func (f lockFixture) tx(t *testing.T, payer, granter sdk.AccAddress, amt int64, msgs ...sdk.Msg) sdk.Tx {
	t.Helper()
	b := f.txConfig.NewTxBuilder()
	require.NoError(t, b.SetMsgs(msgs...))
	if payer != nil {
		b.SetFeePayer(payer)
	}
	if granter != nil {
		b.SetFeeGranter(granter)
	}
	b.SetFeeAmount(lockCoins(amt))
	return b.GetTx()
}

func (f lockFixture) ante(t *testing.T, ctx sdk.Context, tx sdk.Tx) error {
	t.Helper()
	called := false
	_, err := (recoverylock.Decorator{L: f.lock}).AnteHandle(ctx, tx, false,
		func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
			called = true
			return ctx, nil
		})
	require.Equal(t, err == nil, called)
	return err
}

func TestRecoveryLockBlockedPaths(t *testing.T) {
	f := newLockFixture(t)
	w, o, r := f.acc(t, f.wallet), f.acc(t, f.other), f.acc(t, f.recovery)
	validator, err := authcodec.NewBech32Codec(app.ValidatorAddressPrefix).BytesToString(f.wallet)
	require.NoError(t, err)
	inner := &banktypes.MsgSend{FromAddress: w, ToAddress: r, Amount: lockCoins(1)}
	// These are signer fixtures. The lock must deny them before their handlers
	// validate module-specific fields or look up live state.
	msgs := []sdk.Msg{
		&banktypes.MsgSend{FromAddress: w, ToAddress: o},
		&banktypes.MsgMultiSend{Inputs: []banktypes.Input{{Address: w}}, Outputs: []banktypes.Output{{Address: r}, {Address: o}}},
		&banktypes.MsgUpdateParams{Authority: w},
		&banktypes.MsgSetSendEnabled{Authority: w},
		&authtypes.MsgUpdateParams{Authority: w},
		&stakingtypes.MsgCreateValidator{ValidatorAddress: validator},
		&stakingtypes.MsgEditValidator{ValidatorAddress: validator},
		&stakingtypes.MsgDelegate{DelegatorAddress: w},
		&stakingtypes.MsgBeginRedelegate{DelegatorAddress: w},
		&stakingtypes.MsgCancelUnbondingDelegation{DelegatorAddress: w},
		&stakingtypes.MsgUpdateParams{Authority: w},
		&slashingtypes.MsgUnjail{ValidatorAddr: validator},
		&distrtypes.MsgSetWithdrawAddress{DelegatorAddress: w, WithdrawAddress: o},
		&distrtypes.MsgFundCommunityPool{Depositor: w},
		&distrtypes.MsgDepositValidatorRewardsPool{Depositor: w},
		&distrtypes.MsgCommunityPoolSpend{Authority: w},
		&distrtypes.MsgUpdateParams{Authority: w},
		&govv1.MsgSubmitProposal{Proposer: w},
		&govv1beta1.MsgSubmitProposal{Proposer: w},
		&govv1.MsgDeposit{Depositor: w},
		&govv1beta1.MsgDeposit{Depositor: w},
		&govv1.MsgCancelProposal{Proposer: w},
		&govv1.MsgExecLegacyContent{Authority: w},
		&govv1.MsgVote{Voter: w},
		&govv1.MsgVoteWeighted{Voter: w},
		&govv1beta1.MsgVote{Voter: w},
		&govv1beta1.MsgVoteWeighted{Voter: w},
		&govv1.MsgUpdateParams{Authority: w},
		&upgradetypes.MsgSoftwareUpgrade{Authority: w},
		&upgradetypes.MsgCancelUpgrade{Authority: w},
		&vestingtypes.MsgCreateVestingAccount{FromAddress: w},
		&vestingtypes.MsgCreatePermanentLockedAccount{FromAddress: w},
		&vestingtypes.MsgCreatePeriodicVestingAccount{FromAddress: w},
		&authz.MsgGrant{Granter: w, Grantee: o},
		&authz.MsgExec{Grantee: w},
		&feegrant.MsgGrantAllowance{Granter: w, Grantee: o},
		&feegrant.MsgRevokeAllowance{Granter: w, Grantee: o},
		&feegrant.MsgPruneAllowances{Pruner: w},
		&transfertypes.MsgTransfer{Sender: w, Token: lockCoins(1)[0]},
		&transfertypes.MsgUpdateParams{Signer: w},
		&clienttypes.MsgCreateClient{Signer: w},
		&channelv1.MsgRecvPacket{Signer: w},
		&channelv1.MsgAcknowledgement{Signer: w},
		&channelv1.MsgTimeout{Signer: w},
		&channelv1.MsgTimeoutOnClose{Signer: w},
		&channelv2.MsgSendPacket{Signer: w},
		&channelv2.MsgRecvPacket{Signer: w},
		&channelv2.MsgAcknowledgement{Signer: w},
		&channelv2.MsgTimeout{Signer: w},
		&wasmtypes.MsgStoreCode{Sender: w},
		&wasmtypes.MsgInstantiateContract{Sender: w},
		&wasmtypes.MsgInstantiateContract2{Sender: w},
		&wasmtypes.MsgExecuteContract{Sender: w, Contract: o, Msg: []byte(fmt.Sprintf(`{"transfer":{"recipient":%q,"amount":"1"}}`, r))},
		&wasmtypes.MsgMigrateContract{Sender: w},
		&wasmtypes.MsgStoreAndInstantiateContract{Authority: w},
		&wasmtypes.MsgStoreAndMigrateContract{Authority: w},
		&wasmtypes.MsgUpdateAdmin{Sender: w},
		&wasmtypes.MsgClearAdmin{Sender: w},
		&wasmtypes.MsgUpdateContractLabel{Sender: w},
		&wasmtypes.MsgSudoContract{Authority: w},
		&wasmtypes.MsgPinCodes{Authority: w},
		&wasmtypes.MsgUnpinCodes{Authority: w},
		&wasmtypes.MsgUpdateInstantiateConfig{Sender: w},
		&wasmtypes.MsgAddCodeUploadParamsAddresses{Authority: w},
		&wasmtypes.MsgRemoveCodeUploadParamsAddresses{Authority: w},
		&wasmtypes.MsgUpdateParams{Authority: w},
		// axelar-core modules
		&auxiliarytypes.BatchRequest{Sender: w},
		auxiliarytypes.NewBatchRequest(f.wallet, []sdk.Msg{inner}),
		rewardtypes.NewRefundMsgRequest(f.wallet, &votetypes.VoteRequest{Sender: w}),
		&rewardtypes.UpdateParamsRequest{Authority: w},
		&axelarnettypes.LinkRequest{Sender: w},
		&axelarnettypes.ConfirmDepositRequest{Sender: w},
		&axelarnettypes.ExecutePendingTransfersRequest{Sender: w},
		&axelarnettypes.RegisterIBCPathRequest{Sender: w},
		&axelarnettypes.AddCosmosBasedChainRequest{Sender: w},
		&axelarnettypes.RegisterAssetRequest{Sender: w},
		&axelarnettypes.RouteIBCTransfersRequest{Sender: w},
		&axelarnettypes.RegisterFeeCollectorRequest{Sender: w},
		&axelarnettypes.RetryIBCTransferRequest{Sender: w},
		&axelarnettypes.RouteMessageRequest{Sender: w},
		&axelarnettypes.CallContractRequest{Sender: w},
		&axelarnettypes.UpdateParamsRequest{Authority: w},
		&evmtypes.SetGatewayRequest{Sender: w},
		&evmtypes.ConfirmGatewayTxRequest{Sender: w},
		&evmtypes.ConfirmGatewayTxsRequest{Sender: w},
		&evmtypes.ConfirmDepositRequest{Sender: w},
		&evmtypes.ConfirmTokenRequest{Sender: w},
		&evmtypes.ConfirmTransferKeyRequest{Sender: w},
		&evmtypes.LinkRequest{Sender: w},
		&evmtypes.CreateBurnTokensRequest{Sender: w},
		&evmtypes.CreateDeployTokenRequest{Sender: w},
		&evmtypes.CreatePendingTransfersRequest{Sender: w},
		&evmtypes.CreateTransferOwnershipRequest{Sender: w},
		&evmtypes.CreateTransferOperatorshipRequest{Sender: w},
		&evmtypes.SignCommandsRequest{Sender: w},
		&evmtypes.AddChainRequest{Sender: w},
		&evmtypes.RetryFailedEventRequest{Sender: w},
		&evmtypes.UpdateParamsRequest{Authority: w},
		&feepolicytypes.UpdateParamsRequest{Authority: w},
		&multisigtypes.StartKeygenRequest{Sender: w},
		&multisigtypes.SubmitPubKeyRequest{Sender: w},
		&multisigtypes.SubmitSignatureRequest{Sender: w},
		&multisigtypes.RotateKeyRequest{Sender: w},
		&multisigtypes.KeygenOptOutRequest{Sender: w},
		&multisigtypes.KeygenOptInRequest{Sender: w},
		&multisigtypes.UpdateParamsRequest{Authority: w},
		&nexustypes.RegisterChainMaintainerRequest{Sender: w},
		&nexustypes.DeregisterChainMaintainerRequest{Sender: w},
		&nexustypes.ActivateChainRequest{Sender: w},
		&nexustypes.DeactivateChainRequest{Sender: w},
		&nexustypes.RegisterAssetFeeRequest{Sender: w},
		&nexustypes.SetTransferRateLimitRequest{Sender: w},
		&nexustypes.EnableLinkDepositRequest{Authority: w},
		&nexustypes.DisableLinkDepositRequest{Authority: w},
		&nexustypes.RetryFailedMessageRequest{Sender: w},
		&nexustypes.UpdateParamsRequest{Authority: w},
		&permissiontypes.UpdateGovernanceKeyRequest{Sender: w},
		&permissiontypes.RegisterControllerRequest{Sender: w},
		&permissiontypes.DeregisterControllerRequest{Sender: w},
		&permissiontypes.UpdateParamsRequest{Authority: w},
		&snapshottypes.RegisterProxyRequest{Sender: w},
		&snapshottypes.DeactivateProxyRequest{Sender: w},
		&snapshottypes.UpdateParamsRequest{Authority: w},
		&votetypes.VoteRequest{Sender: w},
		&votetypes.UpdateParamsRequest{Authority: w},
	}
	for _, msg := range msgs {
		t.Run(sdk.MsgTypeURL(msg), func(t *testing.T) {
			tx := f.tx(t, f.payer, nil, 1, msg)
			require.ErrorIs(t, f.ante(t, f.ctx, tx), recoverylock.ErrLocked)
		})
	}
}

func TestRecoveryLockAllowedPaths(t *testing.T) {
	f := newLockFixture(t)
	w, r := f.acc(t, f.wallet), f.acc(t, f.recovery)
	validator, err := authcodec.NewBech32Codec(app.ValidatorAddressPrefix).BytesToString(f.wallet)
	require.NoError(t, err)
	allowed := []sdk.Msg{
		&banktypes.MsgSend{FromAddress: w, ToAddress: r, Amount: lockCoins(2)},
		&authz.MsgRevoke{Granter: w, Grantee: f.acc(t, f.other), MsgTypeUrl: "/cosmos.bank.v1beta1.MsgSend"},
		&distrtypes.MsgSetWithdrawAddress{DelegatorAddress: w, WithdrawAddress: w},
		&distrtypes.MsgSetWithdrawAddress{DelegatorAddress: w, WithdrawAddress: r},
	}
	for _, msg := range allowed {
		require.NoError(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, msg)), "%T", msg)
	}
	require.NoError(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, allowed[:2]...)), "several allowed messages in one transaction")
	require.ErrorContains(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, allowed...)), "separate transaction")
	for _, msg := range []sdk.Msg{
		&stakingtypes.MsgUndelegate{DelegatorAddress: w, ValidatorAddress: validator, Amount: lockCoins(2)[0]},
		&distrtypes.MsgWithdrawDelegatorReward{DelegatorAddress: w, ValidatorAddress: validator},
		&distrtypes.MsgWithdrawValidatorCommission{ValidatorAddress: validator},
	} {
		tx := f.tx(t, f.payer, nil, 1, msg)
		for _, dest := range []sdk.AccAddress{f.wallet, f.recovery} {
			f.withdraw.addr = dest
			require.NoError(t, f.ante(t, f.ctx, tx), "%T", msg)
		}
		f.withdraw.addr = f.other
		require.ErrorIs(t, f.ante(t, f.ctx, tx), recoverylock.ErrLocked, "%T", msg)
		f.withdraw.addr = nil
	}
	// A listed wallet's allowed message is refused inside a wrapper it signs.
	inner := &banktypes.MsgSend{FromAddress: w, ToAddress: r, Amount: lockCoins(2)}
	batch := auxiliarytypes.NewBatchRequest(f.wallet, []sdk.Msg{inner})
	require.ErrorContains(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, batch)), "BatchRequest is not allowed")
}

type testRouter struct{}

func (testRouter) Handler(sdk.Msg) baseapp.MsgServiceHandler {
	return func(sdk.Context, sdk.Msg) (*sdk.Result, error) { return &sdk.Result{}, nil }
}

func (r testRouter) HandlerByTypeURL(string) baseapp.MsgServiceHandler { return r.Handler(nil) }

func TestRecoveryLockFeesWindowAndDispatch(t *testing.T) {
	f := newLockFixture(t)
	w, r, o := f.acc(t, f.wallet), f.acc(t, f.recovery), f.acc(t, f.other)
	bad := &banktypes.MsgSend{FromAddress: w, ToAddress: o, Amount: lockCoins(2)}
	good := &banktypes.MsgSend{FromAddress: w, ToAddress: r, Amount: lockCoins(2)}
	ordinary := &banktypes.MsgSend{FromAddress: o, ToAddress: w, Amount: lockCoins(2)}
	for _, tx := range []sdk.Tx{
		f.tx(t, nil, nil, 1, good),
		f.tx(t, f.other, nil, 1, good),
		f.tx(t, f.payer, nil, 0, good),
		f.tx(t, f.payer, f.other, 1, good),
		f.tx(t, f.other, f.wallet, 1, ordinary),
		f.tx(t, f.wallet, nil, 1, ordinary),
		f.tx(t, f.payer, nil, 1, ordinary, bad),
	} {
		require.ErrorIs(t, f.ante(t, f.ctx, tx), recoverylock.ErrLocked)
	}
	require.NoError(t, f.ante(t, f.ctx, f.tx(t, nil, f.other, 1, ordinary)))
	tx := f.tx(t, nil, nil, 1, bad)
	before := f.ctx.WithBlockHeight(lockHeight - 1)
	require.NoError(t, f.ante(t, before, tx))
	require.ErrorIs(t, f.ante(t, f.ctx, tx), recoverylock.ErrLocked)
	require.NoError(t, f.ante(t, f.ctx.WithBlockTime(time.Unix(4102444800, 0)), tx))
	require.ErrorIs(t, f.ante(t, before.WithIsCheckTx(true), tx), recoverylock.ErrLocked)
	restart := f.ctx.WithBlockHeight(0).WithBlockTime(time.Time{}).WithIsCheckTx(true)
	require.ErrorIs(t, f.ante(t, restart, tx), recoverylock.ErrLocked)

	wrap := func(msg sdk.Msg) sdk.Msg {
		exec := authz.NewMsgExec(f.other, []sdk.Msg{msg})
		return &exec
	}
	execGood, execBad := wrap(good), wrap(bad)
	require.ErrorIs(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, execGood)), recoverylock.ErrLocked)
	require.ErrorIs(t, f.ante(t, f.ctx, f.tx(t, nil, nil, 1, execGood)), recoverylock.ErrLocked)
	require.ErrorIs(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, execBad)), recoverylock.ErrLocked)

	// Batch and refund wrappers of an unlisted sender: the lock descends into
	// them and finds a listed signer only if the wrapper signer is listed.
	batchOrdinary := auxiliarytypes.NewBatchRequest(f.other, []sdk.Msg{ordinary})
	require.NoError(t, f.ante(t, f.ctx, f.tx(t, nil, nil, 1, batchOrdinary)))
	batchListedInner := auxiliarytypes.NewBatchRequest(f.other, []sdk.Msg{bad})
	require.ErrorIs(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, batchListedInner)), recoverylock.ErrLocked)
	refundListedInner := rewardtypes.NewRefundMsgRequest(f.other, &votetypes.VoteRequest{Sender: w})
	require.ErrorIs(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, refundListedInner)), recoverylock.ErrLocked)
	refundOrdinary := rewardtypes.NewRefundMsgRequest(f.other, &votetypes.VoteRequest{Sender: o})
	require.NoError(t, f.ante(t, f.ctx, f.tx(t, nil, nil, 1, refundOrdinary)))

	router := recoverylock.Router{Inner: testRouter{}, L: f.lock}
	for _, msg := range []sdk.Msg{execGood, good, batchListedInner, refundListedInner} {
		_, err := router.Handler(msg)(f.ctx, msg)
		require.ErrorIs(t, err, recoverylock.ErrLocked, "%T", msg)
	}
	_, err := router.HandlerByTypeURL(sdk.MsgTypeURL(good))(f.ctx, good)
	require.ErrorIs(t, err, recoverylock.ErrLocked)
	for _, msg := range []sdk.Msg{ordinary, batchOrdinary, refundOrdinary} {
		_, err = router.Handler(msg)(f.ctx, msg)
		require.NoError(t, err, "%T", msg)
	}
	_, err = router.Handler(good)(before, good)
	require.NoError(t, err)

	unlistedNested, listedNested := sdk.Msg(ordinary), sdk.Msg(good)
	for i := 0; i < 7; i++ {
		unlistedNested = wrap(unlistedNested)
		listedNested = wrap(listedNested)
	}
	require.NoError(t, f.ante(t, f.ctx, f.tx(t, nil, nil, 1, unlistedNested)))
	require.ErrorIs(t, f.ante(t, f.ctx, f.tx(t, f.payer, nil, 1, listedNested)), recoverylock.ErrLocked)
}

func TestRecoveryLockStakingHooks(t *testing.T) {
	f := newLockFixture(t)
	hooks := recoverylock.StakingHooks{L: f.lock}
	f.withdraw.addr = f.other
	require.NoError(t, hooks.BeforeDelegationSharesModified(f.ctx.WithBlockHeight(lockHeight-1), f.wallet, nil))
	require.NoError(t, hooks.BeforeDelegationRemoved(f.ctx, f.other, nil))
	require.Zero(t, f.withdraw.reads)
	require.NoError(t, hooks.BeforeDelegationSharesModified(f.ctx, f.wallet, nil))
	require.Equal(t, 1, f.withdraw.deletes)
	f.withdraw.addr = f.recovery
	require.NoError(t, hooks.BeforeDelegationRemoved(f.ctx, f.wallet, nil))
	require.Equal(t, 1, f.withdraw.deletes)
	f.withdraw.addr = f.other
	require.NoError(t, hooks.AfterValidatorRemoved(f.ctx, nil, sdk.ValAddress(f.wallet)))
	require.Equal(t, 2, f.withdraw.deletes)
}

type stakingBankSpy struct {
	stakingtypes.BankKeeper
	delegations int
}

func (b *stakingBankSpy) DelegateCoinsFromAccountToModule(context.Context, sdk.AccAddress, string, sdk.Coins) error {
	b.delegations++
	return nil
}

func TestRecoveryLockStakingBank(t *testing.T) {
	f := newLockFixture(t)
	inner := &stakingBankSpy{}
	bank := recoverylock.StakingBank{L: f.lock, BankKeeper: inner}
	pool := stakingtypes.BondedPoolName
	require.ErrorIs(t, bank.DelegateCoinsFromAccountToModule(f.ctx, f.wallet, pool, lockCoins(1)), recoverylock.ErrLocked)
	require.Zero(t, inner.delegations)
	require.NoError(t, bank.DelegateCoinsFromAccountToModule(f.ctx, f.other, pool, lockCoins(1)))
	require.NoError(t, bank.DelegateCoinsFromAccountToModule(f.ctx.WithBlockHeight(lockHeight-1), f.wallet, pool, lockCoins(1)))
	require.Equal(t, 2, inner.delegations)
}

func fund(t testing.TB, a *app.AxelarApp, ctx sdk.Context, amount int64, addrs ...sdk.AccAddress) {
	t.Helper()
	acct := app.GetKeeper[authkeeper.AccountKeeper](a.Keepers)
	bank := app.GetKeeper[bankkeeper.BaseKeeper](a.Keepers)
	for _, addr := range addrs {
		if acct.GetAccount(ctx, addr) == nil {
			acct.SetAccount(ctx, acct.NewAccountWithAddress(ctx, addr))
		}
		require.NoError(t, bank.MintCoins(ctx, minttypes.ModuleName, lockCoins(amount)))
		require.NoError(t, bank.SendCoinsFromModuleToAccount(ctx, minttypes.ModuleName, addr, lockCoins(amount)))
	}
}

func TestRecoveryLockAppWiring(t *testing.T) {
	useLockTestConfig(t)
	a := newLockTestApp(t)
	require.NotNil(t, a.RecoveryLock)
	ctx := lockTestCtx(a, lockHeight)
	walletKey := placeholderKey("recoverylock-test-listed-0")
	payerKey := placeholderKey("recoverylock-test-fee-payer-0")
	otherKey := placeholderKey("recoverylock-unlisted")
	wallet, payer := sdk.AccAddress(walletKey.PubKey().Address()), sdk.AccAddress(payerKey.PubKey().Address())
	other := sdk.AccAddress(otherKey.PubKey().Address())
	recovery := placeholderAddress("recoverylock-test-recovery")
	bank := app.GetKeeper[bankkeeper.BaseKeeper](a.Keepers)
	fund(t, a, ctx, 1000, wallet, payer, other)

	buildTx := func(dest sdk.AccAddress, keys ...*secp256k1.PrivKey) sdk.Tx {
		msg := &banktypes.MsgSend{FromAddress: wallet.String(), ToAddress: dest.String(), Amount: lockCoins(2)}
		return signedLockTestTx(t, a, ctx, payer, msg, keys...)
	}
	ante := a.AnteHandler()
	payerStart := bank.GetBalance(ctx, payer, lockDenom)
	_, err := ante(ctx, buildTx(other, walletKey, payerKey), false)
	require.ErrorIs(t, err, recoverylock.ErrLocked)
	require.Equal(t, payerStart, bank.GetBalance(ctx, payer, lockDenom))
	cache, _ := ctx.CacheContext()
	_, err = ante(cache, buildTx(recovery, walletKey), false)
	require.Error(t, err, "the registered payer must sign")
	acceptedCtx, err := ante(ctx, buildTx(recovery, walletKey, payerKey), false)
	require.NoError(t, err)
	require.Equal(t, payerStart.Sub(lockCoins(3)[0]), bank.GetBalance(ctx, payer, lockDenom))

	walletStart := bank.GetBalance(ctx, wallet, lockDenom)
	// direct debits of a listed wallet outside the recovery address
	require.ErrorIs(t, bank.SendCoinsFromAccountToModule(acceptedCtx, wallet, authtypes.FeeCollectorName, lockCoins(1)), recoverylock.ErrLocked)
	require.ErrorIs(t, bank.SendCoins(acceptedCtx, wallet, axelarnettypes.AxelarIBCAccount, lockCoins(1)), recoverylock.ErrLocked, "general message dust debit")
	require.ErrorIs(t, bank.SendCoinsFromAccountToModule(acceptedCtx, wallet, nexustypes.ModuleName, lockCoins(1)), recoverylock.ErrLocked, "nexus burn")
	transferK := app.GetKeeper[ibctransferkeeper.Keeper](a.Keepers)
	escrow := transfertypes.GetEscrowAddress(transfertypes.PortID, "channel-0")
	require.ErrorIs(t, transferK.EscrowCoin(acceptedCtx, wallet, escrow, lockCoins(1)[0]), recoverylock.ErrLocked, "IBC escrow")
	require.Equal(t, walletStart, bank.GetBalance(ctx, wallet, lockDenom))
	// unlisted accounts are unaffected
	require.NoError(t, bank.SendCoins(acceptedCtx, other, axelarnettypes.AxelarIBCAccount, lockCoins(1)))

	msg := &banktypes.MsgSend{FromAddress: wallet.String(), ToAddress: recovery.String(), Amount: lockCoins(2)}
	handler := a.MsgServiceRouter().Handler(msg)
	require.NotNil(t, handler)
	_, err = handler(acceptedCtx, msg)
	require.NoError(t, err)
	require.Equal(t, walletStart.Sub(lockCoins(2)[0]), bank.GetBalance(ctx, wallet, lockDenom))
	require.Equal(t, lockCoins(2)[0], bank.GetBalance(ctx, recovery, lockDenom))

	// authz grant created before activation, executed by the grantee
	authzK := app.GetKeeper[authzkeeper.Keeper](a.Keepers)
	expiry := ctx.BlockTime().Add(time.Hour)
	require.NoError(t, authzK.SaveGrant(ctx, other, wallet, authz.NewGenericAuthorization(sdk.MsgTypeURL(msg)), &expiry))
	_, err = authzK.DispatchActions(ctx, other, []sdk.Msg{msg})
	require.ErrorIs(t, err, recoverylock.ErrLocked)

	// a listed wallet cannot delegate, even through the message server
	delegate := &stakingtypes.MsgDelegate{DelegatorAddress: wallet.String(), ValidatorAddress: firstValidator(t, a, ctx), Amount: lockCoins(1)[0]}
	_, err = a.MsgServiceRouter().Handler(delegate)(ctx, delegate)
	require.ErrorIs(t, err, recoverylock.ErrLocked)

	// batch of a listed sender, signed and paid by a fee payer, is refused in ante
	batch := auxiliarytypes.NewBatchRequest(wallet, []sdk.Msg{msg})
	_, err = ante(ctx, signedLockTestTx(t, a, ctx, payer, batch, walletKey, payerKey), false)
	require.ErrorIs(t, err, recoverylock.ErrLocked)

	for _, absent := range []string{
		"/ibc.applications.interchain_accounts.controller.v1.MsgSendTx",
		"/ibc.applications.interchain_accounts.host.v1.MsgUpdateParams",
		"/cosmos.staking.v1beta1.MsgTokenizeShares",
		"/cosmos.staking.v1beta1.MsgRedeemTokensForShares",
		"/cosmos.vesting.v1beta1.MsgCreateVestingAccount",
		"/cosmos.vesting.v1beta1.MsgCreatePermanentLockedAccount",
		"/cosmos.vesting.v1beta1.MsgCreatePeriodicVestingAccount",
		"/axelar.axelarnet.v1beta1.LinkRequest",
		"/axelar.axelarnet.v1beta1.ConfirmDepositRequest",
		"/axelar.axelarnet.v1beta1.CallContractRequest",
		"/axelar.evm.v1beta1.LinkRequest",
		"/axelar.evm.v1beta1.ConfirmDepositRequest",
	} {
		require.Nil(t, a.MsgServiceRouter().HandlerByTypeURL(absent), absent)
	}
}

func TestRecoveryLockSignedRevokeAndSend(t *testing.T) {
	useLockTestConfig(t)
	a := newLockTestApp(t)
	walletKey := placeholderKey("recoverylock-test-listed-0")
	payerKey := placeholderKey("recoverylock-test-fee-payer-0")
	wallet := sdk.AccAddress(walletKey.PubKey().Address())
	payer := sdk.AccAddress(payerKey.PubKey().Address())
	other := placeholderAddress("recoverylock-unlisted")
	recovery := placeholderAddress("recoverylock-test-recovery")

	at := time.Unix(1_750_000_000, 0)
	ctx := lockTestCtx(a, 0)
	fund(t, a, ctx, 1000, wallet, payer, other)
	staking := app.GetKeeper[stakingkeeper.Keeper](a.Keepers)
	vals, err := staking.GetAllValidators(ctx)
	require.NoError(t, err)
	require.Len(t, vals, 1)
	proposer, err := vals[0].GetConsAddr()
	require.NoError(t, err)
	authzK := app.GetKeeper[authzkeeper.Keeper](a.Keepers)
	bank := app.GetKeeper[bankkeeper.BaseKeeper](a.Keepers)
	bad := &banktypes.MsgSend{FromAddress: wallet.String(), ToAddress: other.String(), Amount: lockCoins(2)}
	good := &banktypes.MsgSend{FromAddress: wallet.String(), ToAddress: recovery.String(), Amount: lockCoins(2)}
	expiry := at.Add(time.Hour)
	require.NoError(t, authzK.SaveGrant(ctx, other, wallet, authz.NewGenericAuthorization(sdk.MsgTypeURL(good)), &expiry))

	finalize := func(height int64, txs ...[]byte) []*abci.ExecTxResult {
		t.Helper()
		block, err := a.FinalizeBlock(&abci.RequestFinalizeBlock{
			Height: height, Time: at.Add(time.Duration(height) * time.Second),
			ProposerAddress: proposer, Txs: txs,
		})
		require.NoError(t, err)
		_, err = a.Commit()
		require.NoError(t, err)
		return block.TxResults
	}
	for height := int64(1); height < lockHeight; height++ {
		finalize(height)
	}
	ctx = a.NewContext(true).WithChainID("lockdev-1")
	encode := func(msgs ...sdk.Msg) []byte {
		t.Helper()
		tx := signedLockTestTxMsgs(t, a, ctx, payer, msgs, walletKey, payerKey)
		data, err := app.MakeEncodingConfig().TxConfig.TxEncoder()(tx)
		require.NoError(t, err)
		return data
	}
	revoke := &authz.MsgRevoke{Granter: wallet.String(), Grantee: other.String(), MsgTypeUrl: sdk.MsgTypeURL(good)}
	badTx, goodTx := encode(bad), encode(revoke, good)
	for _, item := range []struct {
		tx       []byte
		accepted bool
	}{{badTx, false}, {goodTx, true}} {
		res, err := a.CheckTx(&abci.RequestCheckTx{Tx: item.tx, Type: abci.CheckTxType_New})
		require.NoError(t, err)
		require.Equal(t, item.accepted, res.Code == 0, res.Log)
	}
	results := finalize(lockHeight, badTx, goodTx)
	require.Len(t, results, 2)
	require.NotZero(t, results[0].Code)
	require.Zero(t, results[1].Code, results[1].Log)
	ctx = a.NewContext(true)
	require.Equal(t, lockCoins(998)[0], bank.GetBalance(ctx, wallet, lockDenom))
	require.Equal(t, lockCoins(997)[0], bank.GetBalance(ctx, payer, lockDenom))
	require.Equal(t, lockCoins(1000)[0], bank.GetBalance(ctx, other, lockDenom))
	require.Equal(t, lockCoins(2)[0], bank.GetBalance(ctx, recovery, lockDenom))
	grant, _ := authzK.GetAuthorization(ctx, other, wallet, sdk.MsgTypeURL(good))
	require.Nil(t, grant)
}

// TestRecoveryLockAppPayoutHooks delegates from a listed wallet before
// activation with its withdraw address set to another account, then
// undelegates after activation: the hooks reset the withdraw address so the
// rewards land in the wallet.
func TestRecoveryLockAppPayoutHooks(t *testing.T) {
	useLockTestConfig(t)
	a := newLockTestApp(t)
	require.NotNil(t, a.RecoveryLock)
	before := lockTestCtx(a, lockHeight-1)
	walletKey := placeholderKey("recoverylock-test-listed-0")
	wallet := sdk.AccAddress(walletKey.PubKey().Address())
	other := placeholderAddress("recoverylock-unlisted")
	fund(t, a, before, 10_000_000, wallet)
	valAddr := firstValidator(t, a, before)
	router := a.MsgServiceRouter()

	setWithdraw := &distrtypes.MsgSetWithdrawAddress{DelegatorAddress: wallet.String(), WithdrawAddress: other.String()}
	_, err := router.Handler(setWithdraw)(before, setWithdraw)
	require.NoError(t, err)
	delegate := &stakingtypes.MsgDelegate{DelegatorAddress: wallet.String(), ValidatorAddress: valAddr, Amount: lockCoins(5_000_000)[0]}
	_, err = router.Handler(delegate)(before, delegate)
	require.NoError(t, err)

	distrK := app.GetKeeper[distrkeeper.Keeper](a.Keepers)
	val, err := sdk.ValAddressFromBech32(valAddr)
	require.NoError(t, err)
	stakingK := app.GetKeeper[stakingkeeper.Keeper](a.Keepers)
	validator, err := stakingK.GetValidator(before, val)
	require.NoError(t, err)
	reward := sdk.NewDecCoins(sdk.NewDecCoin(lockDenom, sdkmath.NewInt(1_000_000)))
	require.NoError(t, distrK.AllocateTokensToValidator(before, validator, reward))
	bank := app.GetKeeper[bankkeeper.BaseKeeper](a.Keepers)
	require.NoError(t, bank.MintCoins(before, minttypes.ModuleName, lockCoins(1_000_000)))
	require.NoError(t, bank.SendCoinsFromModuleToModule(before, minttypes.ModuleName, distrtypes.ModuleName, lockCoins(1_000_000)))

	ctx := lockTestCtx(a, lockHeight)
	otherStart := bank.GetBalance(ctx, other, lockDenom)
	walletStart := bank.GetBalance(ctx, wallet, lockDenom)
	undelegate := &stakingtypes.MsgUndelegate{DelegatorAddress: wallet.String(), ValidatorAddress: valAddr, Amount: lockCoins(1_000_000)[0]}
	_, err = router.Handler(undelegate)(ctx, undelegate)
	require.NoError(t, err)
	withdraw, err := distrK.GetDelegatorWithdrawAddr(ctx, wallet)
	require.NoError(t, err)
	require.Equal(t, wallet, withdraw)
	require.Equal(t, otherStart, bank.GetBalance(ctx, other, lockDenom))
	require.True(t, bank.GetBalance(ctx, wallet, lockDenom).IsGTE(walletStart))
	require.True(t, bank.GetBalance(ctx, wallet, lockDenom).Amount.GT(walletStart.Amount), "rewards paid to the wallet")
}

func firstValidator(t testing.TB, a *app.AxelarApp, ctx sdk.Context) string {
	t.Helper()
	vals, err := app.GetKeeper[stakingkeeper.Keeper](a.Keepers).GetAllValidators(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, vals)
	return vals[0].OperatorAddress
}

func signedLockTestTx(t testing.TB, a *app.AxelarApp, ctx sdk.Context, payer sdk.AccAddress, msg sdk.Msg, keys ...*secp256k1.PrivKey) sdk.Tx {
	t.Helper()
	return signedLockTestTxMsgs(t, a, ctx, payer, []sdk.Msg{msg}, keys...)
}

func signedLockTestTxMsgs(t testing.TB, a *app.AxelarApp, ctx sdk.Context, payer sdk.AccAddress, msgs []sdk.Msg, keys ...*secp256k1.PrivKey) sdk.Tx {
	t.Helper()
	txConfig := app.MakeEncodingConfig().TxConfig
	acct := app.GetKeeper[authkeeper.AccountKeeper](a.Keepers)
	b := txConfig.NewTxBuilder()
	require.NoError(t, b.SetMsgs(msgs...))
	if payer != nil {
		b.SetFeePayer(payer)
	}
	b.SetFeeAmount(lockCoins(3))
	b.SetGasLimit(300_000)
	mode := signing.SignMode_SIGN_MODE_DIRECT
	sigs := make([]signing.SignatureV2, len(keys))
	for i, key := range keys {
		addr := sdk.AccAddress(key.PubKey().Address())
		sigs[i] = signing.SignatureV2{PubKey: key.PubKey(), Data: &signing.SingleSignatureData{SignMode: mode},
			Sequence: acct.GetAccount(ctx, addr).GetSequence()}
	}
	require.NoError(t, b.SetSignatures(sigs...))
	for i, key := range keys {
		addr := sdk.AccAddress(key.PubKey().Address())
		account := acct.GetAccount(ctx, addr)
		var err error
		sigs[i], err = clienttx.SignWithPrivKey(ctx, mode, authsigning.SignerData{
			Address: addr.String(), ChainID: ctx.ChainID(), AccountNumber: account.GetAccountNumber(),
			Sequence: account.GetSequence(), PubKey: key.PubKey(),
		}, b, key, txConfig, account.GetSequence())
		require.NoError(t, err)
	}
	require.NoError(t, b.SetSignatures(sigs...))
	encoded, err := txConfig.TxEncoder()(b.GetTx())
	require.NoError(t, err)
	decoded, err := txConfig.TxDecoder()(encoded)
	require.NoError(t, err)
	return decoded
}

// benchLockConfig returns a test configuration with n generated listed
// addresses, each with its own generated recovery address, and the eight fee
// payers of recoverylock/testdata.
func benchLockConfig(tb testing.TB, n int) (listed, params []byte) {
	tb.Helper()
	gen := func(prefix string, i int) string {
		digest := sha256.Sum256([]byte(fmt.Sprintf("%s-%d", prefix, i)))
		return sdk.AccAddress(digest[:20]).String()
	}
	var list strings.Builder
	recoveries := make(map[string]string, n)
	for i := 0; i < n; i++ {
		wallet := gen("recoverylock-bench-listed", i)
		list.WriteString(wallet + "\n")
		recoveries[wallet] = gen("recoverylock-bench-recovery", i)
	}
	listed = []byte(list.String())
	payers := make([]string, 8)
	for i := range payers {
		payers[i] = placeholderAddress(fmt.Sprintf("recoverylock-test-fee-payer-%d", i)).String()
	}
	params, err := json.Marshal(map[string]any{
		"enabled": true, "recovery_addresses": recoveries, "fee_payers": payers,
		"activation_height": lockHeight, "expiry_time": 4102444800,
		"list_sha256": fmt.Sprintf("%x", sha256.Sum256(listed)), "list_count": n, "test_values": true,
	})
	require.NoError(tb, err)
	return listed, params
}

// BenchmarkRecoveryLockConfig10k measures the startup load and validation of
// a 10,000 address list.
func BenchmarkRecoveryLockConfig10k(b *testing.B) {
	ac := authcodec.NewBech32Codec(app.AccountAddressPrefix)
	b.Cleanup(recoverylock.UseTestConfig(benchLockConfig(b, 10_000)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if recoverylock.MustConfig("lockdev-1", ac, nil, nil) == nil {
			b.Fatal("config disabled")
		}
	}
}

// BenchmarkRecoveryLockAnte measures the full ante handler for an ordinary
// bank send between unlisted accounts, with the committed (disabled)
// configuration and with an active 10,000 address list.
func BenchmarkRecoveryLockAnte(b *testing.B) {
	for _, bc := range []struct {
		name   string
		listed int
	}{{"disabled", 0}, {"active-10k", 10_000}} {
		b.Run(bc.name, func(b *testing.B) {
			if bc.listed > 0 {
				b.Cleanup(recoverylock.UseTestConfig(benchLockConfig(b, bc.listed)))
			}
			a := newLockTestApp(b)
			require.Equal(b, bc.listed > 0, a.RecoveryLock != nil)
			ctx := lockTestCtx(a, lockHeight)
			senderKey := placeholderKey("recoverylock-bench-sender")
			sender := sdk.AccAddress(senderKey.PubKey().Address())
			fund(b, a, ctx, 1_000_000, sender)
			msg := &banktypes.MsgSend{FromAddress: sender.String(), ToAddress: placeholderAddress("recoverylock-unlisted").String(), Amount: lockCoins(1)}
			tx := signedLockTestTx(b, a, ctx, nil, msg, senderKey)
			ante := a.AnteHandler()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				cache, _ := ctx.CacheContext()
				if _, err := ante(cache, tx, false); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
