package app

import (
	"maps"
	"slices"

	"cosmossdk.io/core/address"
	"cosmossdk.io/log"
	bam "github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/codec"
	authkeeper "github.com/cosmos/cosmos-sdk/x/auth/keeper"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/axelarnetwork/axelar-core/app/recoverylock"
	axelarnetTypes "github.com/axelarnetwork/axelar-core/x/axelarnet/types"
)

// recoveryLockWiring supplies the app keepers with the lock-aware interfaces.
type recoveryLockWiring struct {
	lock *recoverylock.Lock
	// dispatchRouter is given to the authz, CosmWasm and IBC transfer keepers.
	dispatchRouter bam.MessageRouter
	// stakingBank is given to the staking keeper.
	stakingBank stakingtypes.BankKeeper
}

// initRecoveryLock validates the embedded recovery lock configuration (a bad
// configuration panics, so the node does not start) and, when it is enabled,
// appends the bank send restriction and returns the wrapped dispatch router
// and staking bank keeper. It must run after the bank keeper is created and
// before the staking, authz, IBC transfer and CosmWasm keepers are created.
func initRecoveryLock(logger log.Logger, appCodec codec.Codec, keepers *KeeperCache, bApp *bam.BaseApp, moduleAccPerms map[string][]string) recoveryLockWiring {
	accountCodec := GetKeeper[authkeeper.AccountKeeper](keepers).AddressCodec()
	bankK := GetKeeper[bankkeeper.BaseKeeper](keepers)

	cfg := recoverylock.MustConfig(bApp.ChainID(), accountCodec, recoveryLockBlockedAddrs(accountCodec, moduleAccPerms), logger)
	lock := recoverylock.New(cfg, appCodec, accountCodec, nil, bApp.LastBlockHeight)
	wiring := recoveryLockWiring{
		dispatchRouter: bApp.MsgServiceRouter(),
		stakingBank:    bankK,
	}
	if lock == nil {
		return wiring
	}

	bankK.AppendSendRestriction(lock.SendRestriction())
	wiring.lock = lock
	wiring.dispatchRouter = recoverylock.Router{Inner: bApp.MsgServiceRouter(), L: lock}
	wiring.stakingBank = recoverylock.StakingBank{BankKeeper: bankK, L: lock}
	return wiring
}

// recoveryLockBlockedAddrs returns every module account and the Axelar IBC
// account, which the configuration may not use as a listed wallet, recovery
// address or fee payer.
func recoveryLockBlockedAddrs(accountCodec address.Codec, moduleAccPerms map[string][]string) map[string]bool {
	blocked := make(map[string]bool, len(moduleAccPerms)+1)
	for _, name := range slices.Sorted(maps.Keys(moduleAccPerms)) {
		s, err := accountCodec.BytesToString(authtypes.NewModuleAddress(name))
		if err != nil {
			panic(err)
		}
		blocked[s] = true
	}
	s, err := accountCodec.BytesToString(axelarnetTypes.AxelarIBCAccount)
	if err != nil {
		panic(err)
	}
	blocked[s] = true
	return blocked
}
