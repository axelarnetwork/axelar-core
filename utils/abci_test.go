package utils_test

import (
	"fmt"
	"testing"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"
	"github.com/cometbft/cometbft/abci/types"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/stretchr/testify/assert"

	fakeMock "github.com/axelarnetwork/axelar-core/testutils/fake/interfaces/mock"
	"github.com/axelarnetwork/axelar-core/utils"
	"github.com/axelarnetwork/axelar-core/utils/mock"
	testutils "github.com/axelarnetwork/utils/test"
)

func setup(t log.TestingT) (sdk.Context, utils.Logger, *fakeMock.MultiStoreMock, *fakeMock.CacheMultiStoreMock) {
	store := &fakeMock.MultiStoreMock{}
	cacheStore := &fakeMock.CacheMultiStoreMock{
		WriteFunc: func() {},
	}
	store.CacheMultiStoreFunc = func() storetypes.CacheMultiStore { return cacheStore }

	ctx := sdk.NewContext(store, tmproto.Header{}, false, log.NewTestLogger(t))
	l := &mock.LoggerMock{LoggerFunc: func(ctx sdk.Context) log.Logger { return log.NewTestLogger(t) }}

	return ctx, l, store, cacheStore
}

func TestRunEndBlocker(t *testing.T) {
	t.Run("should recover and return nil if end blocker panics", func(t *testing.T) {
		ctx, l, store, cacheStore := setup(t)

		actual := utils.RunCached(ctx, l, func(sdk.Context) ([]types.ValidatorUpdate, error) {
			panic(fmt.Errorf("panic"))
		})

		assert.Nil(t, actual)
		assert.Len(t, store.CacheMultiStoreCalls(), 1)
		assert.Len(t, cacheStore.WriteCalls(), 0)
	})

	t.Run("should return nil and not write if end blocker fails", func(t *testing.T) {
		ctx, l, store, cacheStore := setup(t)

		actual := utils.RunCached(ctx, l, func(sdk.Context) ([]types.ValidatorUpdate, error) {
			return []types.ValidatorUpdate{{}}, fmt.Errorf("error")
		})

		assert.Nil(t, actual)
		assert.Len(t, store.CacheMultiStoreCalls(), 1)
		assert.Len(t, cacheStore.WriteCalls(), 0)
	})

	t.Run("should return updates and write if end blocker succeeds", func(t *testing.T) {
		ctx, l, store, cacheStore := setup(t)

		expected := []types.ValidatorUpdate{{}}
		actual := utils.RunCached(ctx, l, func(sdk.Context) ([]types.ValidatorUpdate, error) {
			return expected, nil
		})

		assert.Equal(t, expected, actual)
		assert.Len(t, store.CacheMultiStoreCalls(), 1)
		assert.Len(t, cacheStore.WriteCalls(), 1)
	})

	var (
		baseCtx sdk.Context
		logger  utils.Logger
	)
	testutils.Given("a base context with event manager", func() {
		ctx, l, store, _ := setup(t)
		logger = l
		baseCtx = ctx.
			WithMultiStore(store).
			WithEventManager(sdk.NewEventManager())
	}).When("running an end blocker that emits events", func() {
		utils.RunCached(baseCtx, logger, func(cachedCtx sdk.Context) ([]types.ValidatorUpdate, error) {
			cachedCtx.EventManager().EmitEvent(sdk.Event{})
			return nil, nil
		})
	}).Then("pass events down to the base context", func(t *testing.T) {
		assert.Len(t, baseCtx.EventManager().Events(), 1)
	}).Run(t)
}

func TestABCIErrorString(t *testing.T) {
	// error text that differs on every call must not change the result
	ptrText := func() string { return fmt.Sprintf("%p", new(int)) }

	assert.Equal(t, "codespace: sdk, code: 18", utils.ABCIErrorString(sdkerrors.ErrInvalidRequest.Wrap(ptrText())))
	assert.Equal(t, "codespace: sdk, code: 18", utils.ABCIErrorString(errorsmod.Wrap(sdkerrors.ErrInvalidRequest.Wrap(ptrText()), ptrText())))
	assert.Equal(t, "codespace: sdk, code: 18", utils.ABCIErrorString(sdkerrors.ErrInvalidRequest))
	assert.Equal(t, "codespace: undefined, code: 1", utils.ABCIErrorString(fmt.Errorf("%s", ptrText())))
	assert.Equal(t, "codespace: undefined, code: 1", utils.ABCIErrorString(errorsmod.Wrap(fmt.Errorf("%s", ptrText()), ptrText())))
	assert.Equal(t, "codespace: custom, code: 7", utils.ABCIErrorString(customCodedErr{text: ptrText()}))
}

type customCodedErr struct{ text string }

func (e customCodedErr) Error() string     { return e.text }
func (e customCodedErr) ABCICode() uint32  { return 7 }
func (e customCodedErr) Codespace() string { return "custom" }
