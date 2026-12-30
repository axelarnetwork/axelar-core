package ante_test

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/stretchr/testify/assert"
	"golang.org/x/exp/maps"

	"github.com/axelarnetwork/axelar-core/app"
	"github.com/axelarnetwork/axelar-core/testutils/rand"
	"github.com/axelarnetwork/axelar-core/x/ante"
	"github.com/axelarnetwork/axelar-core/x/ante/types/mock"
	auxiliarytypes "github.com/axelarnetwork/axelar-core/x/auxiliary/types"
	axelarnet "github.com/axelarnetwork/axelar-core/x/axelarnet/types"
	evm "github.com/axelarnetwork/axelar-core/x/evm/types"
	multisig "github.com/axelarnetwork/axelar-core/x/multisig/types"
	"github.com/axelarnetwork/axelar-core/x/permission/exported"
	"github.com/axelarnetwork/utils/slices"
	. "github.com/axelarnetwork/utils/test"
)

func TestRestrictedTx(t *testing.T) {
	var (
		handler    sdk.AnteDecorator
		permission *mock.PermissionMock
		tx         *mock.TxMock
		signer     string
	)
	encodingConfig := app.MakeEncodingConfig()
	govAccount := rand.AccAddr()

	signerHasAnyRole := func() {
		signer = rand.AccAddr().String()
		permission.GetRoleFunc = func(sdk.Context, sdk.AccAddress) exported.Role {
			return exported.Role(rand.Of(maps.Keys(exported.Role_name)...))
		}
	}

	signerIsNot := func(role exported.Role) func() {
		return func() {
			signer = rand.AccAddr().String()
			permission.GetRoleFunc = func(sdk.Context, sdk.AccAddress) exported.Role {
				filtered := slices.Filter(maps.Keys(exported.Role_name), func(k int32) bool { return k != int32(role) })
				return exported.Role(rand.Of(filtered...))
			}
		}
	}

	signerIsGovAccount := func() {
		signer = govAccount.String()
		permission.GetRoleFunc = func(_ sdk.Context, addr sdk.AccAddress) exported.Role {
			if addr.Empty() {
				return exported.ROLE_UNRESTRICTED
			}
			return exported.ROLE_UNRESTRICTED
		}
	}

	signerIsEmpty := func() {
		signer = ""
		permission.GetRoleFunc = func(_ sdk.Context, addr sdk.AccAddress) exported.Role {
			if addr.Empty() {
				return exported.ROLE_UNRESTRICTED
			}
			panic("GetRole should not be called with non-empty address when signer is empty")
		}
	}

	letTxThrough := func(t *testing.T) {
		_, err := handler.AnteHandle(sdk.Context{}, tx, false,
			func(sdk.Context, sdk.Tx, bool) (sdk.Context, error) { return sdk.Context{}, nil })
		assert.NoError(t, err)
	}

	stopTx := func(t *testing.T) {
		_, err := handler.AnteHandle(sdk.Context{}, tx, false,
			func(sdk.Context, sdk.Tx, bool) (sdk.Context, error) { return sdk.Context{}, nil })
		assert.Error(t, err)
	}

	txWithMsg := func(msg sdk.Msg) *mock.TxMock {
		return &mock.TxMock{
			GetMsgsFunc: func() []sdk.Msg {
				return slices.Expand(func(_ int) sdk.Msg {
					return msg
				}, int(rand.I64Between(1, 20)))
			},
		}
	}

	msgRoleIsUnrestricted := func() { tx = txWithMsg(&evm.LinkRequest{Sender: signer}) }
	msgRoleIsUnspecified := func() { tx = txWithMsg(&banktypes.MsgSend{FromAddress: signer}) }
	msgRoleIsChainManagement := func() { tx = txWithMsg(&evm.CreateDeployTokenRequest{Sender: signer}) }
	msgRoleIsAccessControl := func() { tx = txWithMsg(&axelarnet.RegisterFeeCollectorRequest{Sender: signer}) }

	Given("a restricted tx ante handler", func() {
		permission = &mock.PermissionMock{}
		handler = ante.NewAnteHandlerDecorator(
			ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encodingConfig.Codec)).ToAnteHandler())
	}).Branch(
		When("signer has any role", signerHasAnyRole).Branch(
			When("msg role is unrestricted", msgRoleIsUnrestricted).
				Then("let the msg through", letTxThrough),
			When("msg role is unspecified", msgRoleIsUnspecified).
				Then("let the msg through", letTxThrough),
		),

		When("signer is not chain management", signerIsNot(exported.ROLE_CHAIN_MANAGEMENT)).
			When("msg role is chain management", msgRoleIsChainManagement).
			Then("stop tx", stopTx),

		When("signer is not access control", signerIsNot(exported.ROLE_ACCESS_CONTROL)).
			When("msg role is access control", msgRoleIsAccessControl).
			Then("stop tx", stopTx),

		When("signer is empty", signerIsEmpty).Branch(
			// These messages are top level, so an empty signer is stopped by base signature
			// verification. (A wrapped inner with an empty signer is instead caught by the wrapper
			// signer check or the authz handler, not here.)
			When("msg role is unrestricted", msgRoleIsUnrestricted).
				Then("let the msg through", letTxThrough),
			When("msg role is unspecified", msgRoleIsUnspecified).
				Then("let the msg through", letTxThrough),
			When("msg role is chain management", msgRoleIsChainManagement).
				Then("stop tx", stopTx),
			When("msg role is access control", msgRoleIsAccessControl).
				Then("stop tx", stopTx),
		),

		// governance proposals bypass ante handlers, so the governance address should behave just like an account
		//without special permissions to prevent unintended permission check bypasses
		When("signer is gov account", signerIsGovAccount).Branch(
			When("msg role is chain management", msgRoleIsChainManagement).
				Then("stop tx", stopTx),
			When("msg role is access control", msgRoleIsAccessControl).
				Then("stop tx", stopTx),
		),
	).Run(t, 20)
}

func TestAuthzMsgExecRejectsRoleGatedMsgs(t *testing.T) {
	encodingConfig := app.MakeEncodingConfig()
	grantee := rand.AccAddr()
	roleHolder := rand.AccAddr()

	permission := &mock.PermissionMock{
		GetRoleFunc: func(_ sdk.Context, addr sdk.AccAddress) exported.Role {
			if addr.Equals(roleHolder) {
				return exported.ROLE_CHAIN_MANAGEMENT
			}
			return exported.ROLE_UNRESTRICTED
		},
	}

	handler := sdk.ChainAnteDecorators(
		ante.NewBatchDecorator(encodingConfig.Codec),
		ante.NewAnteHandlerDecorator(
			ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encodingConfig.Codec)).ToAnteHandler()),
	)
	execTx := func(inner sdk.Msg) error {
		exec := authz.NewMsgExec(grantee, []sdk.Msg{inner})
		tx := &mock.FeeTxMock{GetMsgsFunc: func() []sdk.Msg { return []sdk.Msg{&exec} }}
		_, err := handler(sdk.Context{}, tx, false)
		return err
	}

	assert.Error(t, execTx(&evm.CreateDeployTokenRequest{Sender: roleHolder.String()}))

	assert.NoError(t, execTx(&govv1.MsgVote{Voter: grantee.String()}))
}

func TestAuthzMsgExecAllowsDelegableRoleGatedMsgs(t *testing.T) {
	encodingConfig := app.MakeEncodingConfig()
	grantee := rand.AccAddr()
	roleHolder := rand.AccAddr()

	permission := &mock.PermissionMock{
		GetRoleFunc: func(_ sdk.Context, addr sdk.AccAddress) exported.Role {
			if addr.Equals(roleHolder) {
				return exported.ROLE_CHAIN_MANAGEMENT
			}
			return exported.ROLE_UNRESTRICTED
		},
	}

	handler := sdk.ChainAnteDecorators(
		ante.NewBatchDecorator(encodingConfig.Codec),
		ante.NewAnteHandlerDecorator(
			ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encodingConfig.Codec)).ToAnteHandler()),
	)
	execTx := func(inners ...sdk.Msg) error {
		exec := authz.NewMsgExec(grantee, inners)
		tx := &mock.FeeTxMock{GetMsgsFunc: func() []sdk.Msg { return []sdk.Msg{&exec} }}
		_, err := handler(sdk.Context{}, tx, false)
		return err
	}

	startKeygen := func(sender sdk.AccAddress) sdk.Msg {
		return &multisig.StartKeygenRequest{Sender: sender.String(), KeyID: "key-1"}
	}
	transferOperatorship := func(sender sdk.AccAddress) sdk.Msg {
		return &evm.CreateTransferOperatorshipRequest{Sender: sender.String(), Chain: "Ethereum", KeyID: "key-1"}
	}

	for _, msg := range []func(sdk.AccAddress) sdk.Msg{startKeygen, transferOperatorship} {
		// the granter holds the role: the grantee may execute on its behalf
		assert.NoError(t, execTx(msg(roleHolder)))
		// the granter does not hold the role: rejected by RestrictedTx on the inner signer
		assert.Error(t, execTx(msg(rand.AccAddr())))
		// the grantee cannot name itself as the inner signer to get around the role check
		assert.Error(t, execTx(msg(grantee)))
		// an allowlisted message does not let a gated one through in the same MsgExec, even though the
		// granter holds the role and RestrictedTx alone would accept it
		assert.ErrorContains(t, execTx(msg(roleHolder), &evm.CreateDeployTokenRequest{Sender: roleHolder.String()}),
			"must not wrap role-restricted messages")
	}
}

// A MsgExec whose inner message has no extractable signer must be rejected at CheckTx, not
// admitted and left to fail in the authz handler after the fee is paid.
func TestMsgExecInnerWithUnextractableSignerIsRejectedAtCheckTx(t *testing.T) {
	encCfg := app.MakeEncodingConfig()
	permission := &mock.PermissionMock{
		GetRoleFunc: func(sdk.Context, sdk.AccAddress) exported.Role { return exported.ROLE_UNRESTRICTED },
	}
	handler := sdk.ChainAnteDecorators(
		ante.NewBatchDecorator(encCfg.Codec),
		ante.NewAnteHandlerDecorator(
			ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encCfg.Codec)).ToAnteHandler()),
	)

	grantee := rand.AccAddr()
	exec := authz.NewMsgExec(grantee, []sdk.Msg{&banktypes.MsgSend{FromAddress: ""}})
	tx := &mock.FeeTxMock{GetMsgsFunc: func() []sdk.Msg { return []sdk.Msg{&exec} }}

	_, err := handler(sdk.Context{}, tx, false)
	assert.Error(t, err, "should be rejected at CheckTx, not in the authz handler after the fee is paid")
}

// A gated batch admitted while the signer holds the role must be evicted on recheck once the role
// is revoked. This is what "RestrictedTx runs on recheck" buys: a role change while the tx waits in
// the mempool is caught, even though the bytes-only wrapper checks are skipped on recheck.
func TestGatedBatchEvictedOnRecheckAfterRoleRevoked(t *testing.T) {
	encodingConfig := app.MakeEncodingConfig()
	roleHolder := rand.AccAddr()

	role := exported.ROLE_CHAIN_MANAGEMENT
	permission := &mock.PermissionMock{
		GetRoleFunc: func(_ sdk.Context, addr sdk.AccAddress) exported.Role {
			if addr.Equals(roleHolder) {
				return role
			}
			return exported.ROLE_UNRESTRICTED
		},
	}

	handler := sdk.ChainAnteDecorators(
		ante.NewBatchDecorator(encodingConfig.Codec),
		ante.NewAnteHandlerDecorator(
			ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encodingConfig.Codec)).ToAnteHandler()),
	)

	batch := auxiliarytypes.NewBatchRequest(roleHolder, []sdk.Msg{&evm.CreateDeployTokenRequest{Sender: roleHolder.String()}})
	tx := &mock.FeeTxMock{GetMsgsFunc: func() []sdk.Msg { return []sdk.Msg{batch} }}

	// admitted on CheckTx while the signer holds the role
	_, err := handler(sdk.Context{}, tx, false)
	assert.NoError(t, err)

	// the role is revoked while the tx sits in the mempool
	role = exported.ROLE_UNRESTRICTED

	// recheck re-runs the role check and evicts it
	_, err = handler(sdk.Context{}.WithIsReCheckTx(true), tx, false)
	assert.ErrorContains(t, err, "is not authorized")
}

func TestRestrictedTxRunsOnRecheck(t *testing.T) {
	encodingConfig := app.MakeEncodingConfig()
	unauthorized := rand.AccAddr()

	var getRoleCalls int
	permission := &mock.PermissionMock{
		GetRoleFunc: func(sdk.Context, sdk.AccAddress) exported.Role {
			getRoleCalls++
			return exported.ROLE_UNRESTRICTED
		},
	}

	// A message that is role-gated, sent by a signer without the role: rejected whenever the
	// decorator runs
	msg := &evm.CreateDeployTokenRequest{Sender: unauthorized.String()}
	tx := &mock.TxMock{GetMsgsFunc: func() []sdk.Msg { return []sdk.Msg{msg} }}
	handler := ante.NewAnteHandlerDecorator(
		ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encodingConfig.Codec)).ToAnteHandler())

	_, err := handler.AnteHandle(sdk.Context{}, tx, false, mockNext)
	assert.Error(t, err)
	assert.Equal(t, 1, getRoleCalls)

	_, err = handler.AnteHandle(sdk.Context{}.WithIsReCheckTx(true), tx, false, mockNext)
	assert.Error(t, err)
	assert.Equal(t, 2, getRoleCalls, "the role check must also run on recheck")
}

func TestRestrictedTxSkipsNonGatedMsgWork(t *testing.T) {
	encodingConfig := app.MakeEncodingConfig()

	var getRoleCalls int
	permission := &mock.PermissionMock{
		GetRoleFunc: func(sdk.Context, sdk.AccAddress) exported.Role {
			getRoleCalls++
			return exported.ROLE_UNRESTRICTED
		},
	}

	// A non-role-gated message must not trigger a signer-role lookup, even with an empty signer.
	msg := &banktypes.MsgSend{}
	tx := &mock.TxMock{GetMsgsFunc: func() []sdk.Msg { return []sdk.Msg{msg} }}
	handler := ante.NewAnteHandlerDecorator(
		ante.ChainMessageAnteDecorators(ante.NewRestrictedTx(permission, encodingConfig.Codec)).ToAnteHandler())

	_, err := handler.AnteHandle(sdk.Context{}, tx, false, mockNext)
	assert.NoError(t, err)
	assert.Equal(t, 0, getRoleCalls, "no signer-role lookup for a non-role-gated message")
}

func mockNext(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) { return ctx, nil }
