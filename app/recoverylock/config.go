// Package recoverylock enforces a height and time bounded policy for listed
// wallets. The configuration is embedded (params.json and listed.txt) and
// validated at startup.
package recoverylock

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"cosmossdk.io/core/address"
	"cosmossdk.io/log"
)

//go:embed listed.txt
var listedFile []byte

//go:embed params.json
var paramsFile []byte

// MinReleaseFeePayers is the minimum fee payer set size in release builds.
const MinReleaseFeePayers = 2

type Config struct {
	chainID          string
	exitCodes        map[string]string
	recoveries       map[string][]byte
	feePayers        map[string]struct{}
	activationHeight int64
	expiryTime       int64
}

func (c *Config) isListed(addr []byte) bool {
	_, ok := c.recoveries[string(addr)]
	return ok
}

func (c *Config) isRecovery(wallet, destination []byte) bool {
	recovery, ok := c.recoveries[string(wallet)]
	return ok && bytes.Equal(recovery, destination)
}

func (c *Config) isFeePayer(addr []byte) bool {
	_, ok := c.feePayers[string(addr)]
	return ok
}

var testAddresses = []string{
	"axelar1p8v4sd70qvvg737wthgeuafc7hh20uf5gzn7aa",
	"axelar1udx7a8ujgc6h95qt9cpxdrcu4t5nkz8s60kcpr",
	"axelar19pl7sv85wc6hhrn9rtgu3p96yczdwft5jy8f0f",
	"axelar1ksdgkxhjctrgxrz6lw232f92fq7sr3hpndrw88",
	"axelar1j03vl40hflp3vqnww596qt0vxp9arzzwpkyd9t",
	"axelar14a2cwlzs3xhkaysy6j98yp2c6fgnr8wxccezhn",
	"axelar1qpwtnpt5fj8fgt9t62ymeunr2hax4f5gxvf48c",
	"axelar10zqegayvn827uccv6yzrhxwh9sq2h4jp00dkhh",
	"axelar1wz6rx30vj0t6yr8as4axrd3zjpln8kczamr4th",
	"axelar16n6yq5e8wz47cywl0ezj22r4xw5yypw7ky0sk6",
	"axelar10swdqw97ntnv0wz3hmeujgaxhccn3g7gj3e5um",
	"axelar1v03vs0xrdkqpmz2s0s25092dzckeqdh9wr2qqc",
}

type params struct {
	ExitCodes         map[string]string `json:"exit_codes"`
	Enabled           bool              `json:"enabled"`
	RecoveryAddresses map[string]string `json:"recovery_addresses"`
	FeePayers         []string          `json:"fee_payers"`
	ActivationHeight  int64             `json:"activation_height"`
	ExpiryTime        int64             `json:"expiry_time"`
	ListSHA256        string            `json:"list_sha256"`
	ListCount         int               `json:"list_count"`
	TestValues        bool              `json:"test_values"`
}

const mainnetChainID = "axelar-dojo-1"

// AddressPrefix is the account address prefix for the release manifest.
const AddressPrefix = "axelar"

var paramsKeys = []string{
	"enabled", "recovery_addresses", "fee_payers", "activation_height", "expiry_time",
	"list_sha256", "list_count", "test_values", "exit_codes",
}

// decodeParams checks case-sensitive field names, duplicate keys, value
// types and trailing data before decoding an embedded manifest.
func decodeParams[T any](b []byte, p *T) error {
	v, err := strictJSON(b)
	if err != nil {
		return err
	}
	top, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("params must be a JSON object")
	}
	for _, key := range slices.Sorted(maps.Keys(top)) {
		if !slices.Contains(paramsKeys, key) {
			return fmt.Errorf("unknown key %q", key)
		}
	}
	return json.Unmarshal(b, p)
}

func parseParams(b []byte) (params, error) {
	var p params
	err := decodeParams(b, &p)
	return p, err
}

func source() (listed, paramsJSON []byte, test bool) {
	if listed, paramsJSON, ok := testConfigOverride(); ok {
		return listed, paramsJSON, true
	}
	return listedFile, paramsFile, testBuild
}

// MustConfig selects the release manifest for axelar-dojo-1. Test builds may
// inject a fixture for a separate chain.
func MustConfig(chainID string, ac address.Codec, blocked map[string]bool, logger log.Logger) *Config {
	if chainID != mainnetChainID {
		if _, _, ok := testConfigOverride(); !ok {
			return nil
		}
	}
	listed, paramsJSON, test := source()
	if chainID == mainnetChainID {
		listed, paramsJSON, test = listedFile, paramsFile, false
	}
	cfg, p, err := parseConfig(listed, paramsJSON, ac, blocked, test)
	if err != nil {
		panic("recovery lock config: " + err.Error())
	}
	mode := "release"
	if test {
		mode = "test"
	}
	paramsSum := fmt.Sprintf("%x", sha256.Sum256(paramsJSON))
	if cfg == nil {
		if chainID == mainnetChainID {
			panic("recovery lock requires an enabled release manifest")
		}
		if logger != nil {
			logger.Info("recovery lock disabled", "params_sha256", paramsSum)
		}
		return nil
	}
	if logger != nil {
		expiry := cfg.expiryTime
		logger.Info("recovery lock config",
			"mode", mode,
			"activation_height", cfg.activationHeight,
			"expiry_time", expiry,
			"expiry_utc", time.Unix(expiry, 0).UTC().Format(time.RFC3339),
			"recovery_count", len(cfg.recoveries),
			"params_sha256", paramsSum,
			"fee_payers", len(cfg.feePayers),
			"list_count", p.ListCount,
			"list_sha256", strings.ToLower(p.ListSHA256),
		)
	}
	return cfg
}

// parseConfig returns a nil Config without error for a valid disabled
// configuration.
func parseConfig(listed, paramsJSON []byte, ac address.Codec, blocked map[string]bool, test bool) (*Config, params, error) {
	p, err := parseParams(paramsJSON)
	if err != nil {
		return nil, p, fmt.Errorf("params: %w", err)
	}
	if !p.Enabled {
		return nil, p, checkDisabled(listed, p)
	}
	cfg, err := build(listed, p, ac, blocked, test)
	return cfg, p, err
}

// checkDisabled refuses a disabled configuration that carries data, so a real
// list with "enabled" left false fails at startup instead of running unlocked.
func checkDisabled(listed []byte, p params) error {
	if p.Enabled || p.ExitCodes != nil || p.RecoveryAddresses != nil || p.FeePayers != nil || p.ActivationHeight != 0 || p.ExpiryTime != 0 ||
		p.ListSHA256 != "" || p.ListCount != 0 || p.TestValues {
		return fmt.Errorf(`params.json sets fields while "enabled" is false`)
	}
	for _, line := range strings.Split(string(listed), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return fmt.Errorf(`listed.txt has entries while "enabled" is false`)
		}
	}
	return nil
}

func build(listed []byte, p params, ac address.Codec, blocked map[string]bool, test bool) (*Config, error) {
	if p.ActivationHeight <= 0 || p.ExpiryTime <= 0 {
		return nil, fmt.Errorf("activation height and expiry time must be positive")
	}
	if len(p.FeePayers) == 0 || len(p.FeePayers) > 16 {
		return nil, fmt.Errorf("need 1 to 16 fee payers")
	}

	if !test {
		if p.TestValues {
			return nil, fmt.Errorf("test values outside a recoverylock_test build")
		}
		if len(p.FeePayers) < MinReleaseFeePayers {
			return nil, fmt.Errorf("release builds need at least %d fee payers, got %d", MinReleaseFeePayers, len(p.FeePayers))
		}

	}
	if err := checkListHash("listed.txt", listed, p.ListSHA256); err != nil {
		return nil, err
	}
	decode := walletDecoder(ac, blocked, test)
	cfg := &Config{
		chainID:          mainnetChainID,
		recoveries:       make(map[string][]byte),
		feePayers:        make(map[string]struct{}, len(p.FeePayers)),
		activationHeight: p.ActivationHeight,
		expiryTime:       p.ExpiryTime,
	}
	lines := strings.Split(string(listed), "\n")
	wallets := make([][]byte, 0, len(lines))
	listedKeys := make(map[string]struct{}, len(lines))
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		wallet, err := decode(fmt.Sprintf("list line %d", i+1), line)
		if err != nil {
			return nil, err
		}
		if _, duplicate := listedKeys[string(wallet)]; duplicate {
			return nil, fmt.Errorf("duplicate listed wallet on line %d", i+1)
		}
		listedKeys[string(wallet)] = struct{}{}
		wallets = append(wallets, wallet)
	}
	if len(wallets) == 0 || len(wallets) != p.ListCount {
		return nil, fmt.Errorf("listed.txt has %d wallets, expected a nonempty list of %d", len(wallets), p.ListCount)
	}
	if len(p.RecoveryAddresses) != len(wallets) {
		return nil, fmt.Errorf("recovery_addresses must have one entry per listed wallet")
	}
	recoveryKeys := make(map[string]struct{})
	for _, wallet := range wallets {
		canonical, err := ac.BytesToString(wallet)
		if err != nil {
			return nil, err
		}
		recovery, err := decode("recovery address for "+canonical, p.RecoveryAddresses[canonical])
		if err != nil {
			return nil, err
		}
		if _, listed := listedKeys[string(recovery)]; listed {
			return nil, fmt.Errorf("a recovery address cannot be a listed wallet")
		}
		cfg.recoveries[string(wallet)] = recovery
		recoveryKeys[string(recovery)] = struct{}{}
	}
	for i, value := range p.FeePayers {
		payer, err := decode(fmt.Sprintf("fee payer %d", i), value)
		if err != nil {
			return nil, err
		}
		key := string(payer)
		_, recovery := recoveryKeys[key]
		if cfg.isListed(payer) || recovery || cfg.isFeePayer(payer) {
			return nil, fmt.Errorf("fee payer %d overlaps a listed wallet, recovery address or another fee payer", i)
		}
		cfg.feePayers[key] = struct{}{}
	}
	cfg.exitCodes = make(map[string]string, len(p.ExitCodes))
	for _, checksum := range slices.Sorted(maps.Keys(p.ExitCodes)) {
		raw, err := hex.DecodeString(checksum)
		kind := p.ExitCodes[checksum]
		if err != nil || len(raw) != sha256.Size || checksum != strings.ToLower(checksum) || exitKinds[kind] == nil {
			return nil, fmt.Errorf("invalid exit code %q", checksum)
		}
		cfg.exitCodes[checksum] = kind
	}
	if test && p.TestValues {
		cfg.chainID = "lockdev-1"
	}
	return cfg, nil
}

func checkListHash(name string, data []byte, expected string) error {
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); !strings.EqualFold(got, expected) {
		return fmt.Errorf("%s sha256 %s does not match params %s", name, got, expected)
	}
	return nil
}

func walletDecoder(ac address.Codec, blocked map[string]bool, test bool) func(string, string) ([]byte, error) {
	return func(what, s string) ([]byte, error) {
		b, err := ac.StringToBytes(s)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", what, s, err)
		}
		if len(b) != 20 {
			return nil, fmt.Errorf("%s %q has %d bytes, want 20", what, s, len(b))
		}
		if !test && slices.Contains(testAddresses, strings.ToLower(s)) {
			return nil, fmt.Errorf("%s %q is a known test address", what, s)
		}
		canon, err := ac.BytesToString(b)
		if err != nil {
			return nil, err
		}
		if _, isBlocked := blocked[canon]; isBlocked {
			return nil, fmt.Errorf("%s %q is a module account or blocked address", what, s)
		}
		return b, nil
	}
}
