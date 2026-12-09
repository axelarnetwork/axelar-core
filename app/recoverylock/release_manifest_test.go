package recoverylock

import (
	"bytes"
	"os"
	"testing"

	"github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/stretchr/testify/require"
)

func TestRecoveryLockReleaseManifest(t *testing.T) {
	if os.Getenv("AXELAR_VALIDATE_RECOVERY_RELEASE") == "" {
		t.Skip("release manifest verification requires AXELAR_VALIDATE_RECOVERY_RELEASE")
	}
	require.False(t, testBuild)
	require.NoError(t, validateReleaseManifest(listedFile, paramsFile))
}

func TestRecoveryLockRejectsReleasePlaceholdersAndFixtures(t *testing.T) {
	list, manifest := readTestData(t)
	require.ErrorContains(t, validateReleaseManifest(list, manifest), "test values")
	pending := bytes.Replace(manifest, []byte(`"activation_height": 20`), []byte(`"activation_height": "SET_BEFORE_TAG"`), 1)
	require.ErrorContains(t, validateReleaseManifest(list, pending), "SET_BEFORE_TAG")
}

func validateReleaseManifest(list, manifest []byte) error {
	if bytes.Contains(manifest, []byte("SET_BEFORE_TAG")) {
		return lockedf("release manifest contains SET_BEFORE_TAG")
	}
	cfg, _, err := parseConfig(list, manifest, address.NewBech32Codec(AddressPrefix), nil, false)
	if err != nil {
		return err
	}
	if cfg == nil {
		return lockedf("release manifest is disabled")
	}
	return nil
}
