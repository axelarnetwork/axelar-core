package app_test

import (
	"testing"

	upgradekeeper "cosmossdk.io/x/upgrade/keeper"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestV162Upgrade tests that the plan v1.6.2 runs at its height and the chain continues, also after a restart.
// The plan is due in the next block, since a binary with the handler stops while the plan is still pending.
func TestV162Upgrade(t *testing.T) {
	c := newTestChain(t)
	upgradeK := getKeeper[upgradekeeper.Keeper](c)

	vmBefore, err := upgradeK.GetModuleVersionMap(c.ctx())
	require.NoError(t, err)

	planHeight := c.height() + 1
	require.NoError(t, upgradeK.ScheduleUpgrade(c.ctx(), upgradetypes.Plan{Name: "v1.6.2", Height: planHeight}))
	c.nextBlock()

	upgradeK = getKeeper[upgradekeeper.Keeper](c)
	_, err = upgradeK.GetUpgradePlan(c.ctx())
	assert.ErrorIs(t, err, upgradetypes.ErrNoUpgradePlanFound)
	name, height, err := upgradeK.GetLastCompletedUpgrade(c.ctx())
	require.NoError(t, err)
	assert.Equal(t, "v1.6.2", name)
	assert.Equal(t, planHeight, height)

	// the default handler runs no migration: no module changes its consensus
	// version between v1.6.1 and v1.6.2 (wasm stays at 4)
	vmAfter, err := upgradeK.GetModuleVersionMap(c.ctx())
	require.NoError(t, err)
	assert.Equal(t, vmBefore, vmAfter)

	// a restarted node finds the handler of the last applied upgrade and continues
	c.app = c.newApp(nil)
	c.nextBlock()
	assert.Equal(t, planHeight+1, c.height())
}

// TestV162PlanCannotReuseV16 tests that a plan named v1.6 cannot be scheduled
// again once it ran, which is why v1.6.2 needs a plan name of its own.
func TestV162PlanCannotReuseV16(t *testing.T) {
	c := newTestChain(t)
	upgradeK := getKeeper[upgradekeeper.Keeper](c)

	require.NoError(t, upgradeK.ScheduleUpgrade(c.ctx(), upgradetypes.Plan{Name: "v1.6", Height: c.height() + 1}))
	c.nextBlock()

	upgradeK = getKeeper[upgradekeeper.Keeper](c)
	name, _, err := upgradeK.GetLastCompletedUpgrade(c.ctx())
	require.NoError(t, err)
	require.Equal(t, "v1.6", name)

	err = upgradeK.ScheduleUpgrade(c.ctx(), upgradetypes.Plan{Name: "v1.6", Height: c.height() + 10})
	assert.ErrorContains(t, err, "already been completed")
	assert.NoError(t, upgradeK.ScheduleUpgrade(c.ctx(), upgradetypes.Plan{Name: "v1.6.2", Height: c.height() + 10}))
}
