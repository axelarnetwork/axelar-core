package types

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	multisig "github.com/axelarnetwork/axelar-core/x/multisig/exported"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
	permission "github.com/axelarnetwork/axelar-core/x/permission/exported"
	rewardtypes "github.com/axelarnetwork/axelar-core/x/reward/types"
)

//go:generate moq -pkg mock -out ./mock/expected_keepers.go . Permission Staking Reward FeePolicy

// MultiSig provides access to the multisig functionality
type MultiSig interface {
	GetNextKeyID(ctx sdk.Context, chain nexus.ChainName) (multisig.KeyID, bool)
	GetActiveKeyIDs(ctx sdk.Context, chain nexus.ChainName) []multisig.KeyID
	GetKey(ctx sdk.Context, keyID multisig.KeyID) (multisig.Key, bool)
}

// Nexus provides access to the nexus functionality
type Nexus interface {
	GetChains(ctx sdk.Context) []nexus.Chain
	IsChainActivated(ctx sdk.Context, chain nexus.Chain) bool
}

// Snapshotter provides access to the snapshot functionality
type Snapshotter interface {
	GetOperator(ctx sdk.Context, proxy sdk.AccAddress) sdk.ValAddress
	GetProxy(ctx sdk.Context, operator sdk.ValAddress) (sdk.AccAddress, bool)
}

// Staking adopts the methods from "github.com/cosmos/cosmos-sdk/x/staking/exported" that are
// actually used by this module
type Staking interface {
	Validator(ctx context.Context, addr sdk.ValAddress) (stakingtypes.ValidatorI, error)
}

// Reward provides access to the reward functionality
type Reward interface {
	SetPendingRefund(ctx sdk.Context, req rewardtypes.RefundMsgRequest, refund rewardtypes.Refund) error
}

// Permission provides access to the permission functionality
type Permission interface {
	GetRole(ctx sdk.Context, address sdk.AccAddress) permission.Role
	GetPauseLevel(ctx sdk.Context) permission.PauseLevel
	IsPauseSkipped(ctx sdk.Context) bool
}

// FeePolicy provides the governance-controlled set of denominations that may be
// used to pay transaction fees (see the x/feepolicy module).
type FeePolicy interface {
	GetAllowedFeeDenoms(ctx sdk.Context) []string
}
