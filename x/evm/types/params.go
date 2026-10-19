package types

import (
	"errors"
	"fmt"

	errorsmod "cosmossdk.io/errors"
	"cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/x/gov/types"
	params "github.com/cosmos/cosmos-sdk/x/params/types"
	gethParams "github.com/ethereum/go-ethereum/params"

	"github.com/axelarnetwork/axelar-core/utils"
	"github.com/axelarnetwork/axelar-core/x/evm/exported"
	nexus "github.com/axelarnetwork/axelar-core/x/nexus/exported"
)

// these constants are kept for compatibility reasons. We can't just change the default params without a data migration,
// but go-ethereum no longer supports these networks
const (
	RopstenChainId uint64 = 3
	RinkebyChainId uint64 = 4
	GoerliChainId  uint64 = 5
)

const blockTimeSpeedUp = 5

// Parameter keys
var (
	KeyChain                 = []byte("chain")
	KeyConfirmationHeight    = []byte("confirmationHeight")
	KeyNetwork               = []byte("network")
	KeyRevoteLockingPeriod   = []byte("revoteLockingPeriod")
	KeyNetworks              = []byte("networks")
	KeyVotingThreshold       = []byte("votingThreshold")
	KeyToken                 = []byte("token")
	KeyBurnable              = []byte("burnable")
	KeyMinVoterCount         = []byte("minVoterCount")
	KeyCommandsGasLimit      = []byte("commandsGasLimit")
	KeyVotingGracePeriod     = []byte("votingGracePeriod")
	KeyEndBlockerLimit       = []byte("endBlockerLimit")
	KeyTransferLimit         = []byte("transferLimit")
	KeyCommandBatchSizeLimit = []byte("commandBatchSizeLimit")
)

// KeyTable returns a subspace.KeyTable that has registered all parameter types in this module's parameter set
func KeyTable() params.KeyTable {
	return params.NewKeyTable().RegisterParamSet(&Params{})
}

// DefaultParams returns the module's parameter set initialized with default values
func DefaultParams() []Params {
	bzToken, err := utils.HexDecode(Token)
	if err != nil {
		panic(err)
	}

	bzBurnable, err := utils.HexDecode(Burnable)
	if err != nil {
		panic(err)
	}

	return []Params{{
		Chain:               exported.Ethereum.Name,
		ConfirmationHeight:  1,
		Network:             Ganache,
		TokenCode:           bzToken,
		Burnable:            bzBurnable,
		RevoteLockingPeriod: 15 * blockTimeSpeedUp,
		Networks: []NetworkInfo{
			{
				Name: Mainnet,
				Id:   math.NewIntFromBigInt(gethParams.MainnetChainConfig.ChainID),
			},
			{
				Name: Ropsten,
				Id:   math.NewIntFromUint64(RopstenChainId),
			},
			{
				Name: Rinkeby,
				Id:   math.NewIntFromUint64(RinkebyChainId),
			},
			{
				Name: Goerli,
				Id:   math.NewIntFromUint64(GoerliChainId),
			},
			{
				Name: Ganache,
				Id:   math.NewIntFromBigInt(gethParams.AllCliqueProtocolChanges.ChainID),
			},
		},
		VotingThreshold:       utils.Threshold{Numerator: 51, Denominator: 100},
		VotingGracePeriod:     2, // even with increased block speed, a short grace period proved to be sufficient
		MinVoterCount:         1,
		CommandsGasLimit:      5000000,
		EndBlockerLimit:       50,
		TransferLimit:         50,
		CommandBatchSizeLimit: DefaultCommandBatchSizeLimit,
	}}
}

// ParamSetPairs implements the ParamSet interface and returns all the key/value pairs
// pairs of evm module's parameters.
func (m *Params) ParamSetPairs() params.ParamSetPairs {
	/*
		because the subspace package makes liberal use of pointers to set and get values from the store,
		this method needs to have a pointer receiver AND NewParamSetPair needs to receive the
		parameter values as pointer arguments, otherwise either the internal type reflection panics or the value will not be
		set on the correct Params data struct
	*/
	return params.ParamSetPairs{
		params.NewParamSetPair(KeyChain, &m.Chain, validateChain),
		params.NewParamSetPair(KeyConfirmationHeight, &m.ConfirmationHeight, validateConfirmationHeight),
		params.NewParamSetPair(KeyNetwork, &m.Network, validateNetwork),
		params.NewParamSetPair(KeyToken, &m.TokenCode, validateBytes),
		params.NewParamSetPair(KeyBurnable, &m.Burnable, validateBurnable),
		params.NewParamSetPair(KeyRevoteLockingPeriod, &m.RevoteLockingPeriod, validateRevoteLockingPeriod),
		params.NewParamSetPair(KeyNetworks, &m.Networks, validateNetworks),
		params.NewParamSetPair(KeyVotingThreshold, &m.VotingThreshold, validateVotingThreshold),
		params.NewParamSetPair(KeyMinVoterCount, &m.MinVoterCount, validateMinVoterCount),
		params.NewParamSetPair(KeyCommandsGasLimit, &m.CommandsGasLimit, validateCommandsGasLimit),
		params.NewParamSetPair(KeyVotingGracePeriod, &m.VotingGracePeriod, validateVotingGracePeriod),
		params.NewParamSetPair(KeyEndBlockerLimit, &m.EndBlockerLimit, validateEndBlockerLimit),
		params.NewParamSetPair(KeyTransferLimit, &m.TransferLimit, validateTransferLimit),
		params.NewParamSetPair(KeyCommandBatchSizeLimit, &m.CommandBatchSizeLimit, validateCommandBatchSizeLimit),
	}
}

func validateChain(chain interface{}) error {
	c, ok := chain.(nexus.ChainName)
	if !ok {
		return fmt.Errorf("invalid parameter type for chain: %T", chain)
	}
	err := c.Validate()
	if err != nil {
		return errorsmod.Wrap(types.ErrInvalidGenesis, "invalid chain name")
	}
	return nil
}

func validateNetwork(network interface{}) error {
	n, ok := network.(string)
	if !ok {
		return fmt.Errorf("invalid parameter type for network: %T", network)
	}
	if n == "" {
		return errorsmod.Wrap(types.ErrInvalidGenesis, "network name cannot be an empty string")
	}
	return nil
}

func validateConfirmationHeight(height interface{}) error {
	h, ok := height.(uint64)
	if !ok {
		return fmt.Errorf("invalid parameter type for confirmation height: %T", height)
	}
	if h < 1 {
		return errorsmod.Wrap(types.ErrInvalidGenesis, "transaction confirmation height must be greater than 0")
	}
	return nil
}

func validateBytes(bytes interface{}) error {
	b, ok := bytes.([]byte)
	if !ok {
		return fmt.Errorf("invalid parameter type for byte slice: %T", bytes)
	}

	if len(b) == 0 {
		return errors.New("byte slice cannot be empty")
	}

	return nil
}

func validateRevoteLockingPeriod(revoteLockingPeriod interface{}) error {
	r, ok := revoteLockingPeriod.(int64)
	if !ok {
		return fmt.Errorf("invalid parameter type for revote lock period: %T", r)
	}

	if r <= 0 {
		return errorsmod.Wrap(types.ErrInvalidGenesis, "revote lock period must be >0")
	}

	return nil
}

func validateVotingGracePeriod(votingGracePeriod interface{}) error {
	r, ok := votingGracePeriod.(int64)
	if !ok {
		return fmt.Errorf("invalid parameter type for voting grace period: %T", r)
	}

	if r < 0 {
		return errorsmod.Wrap(types.ErrInvalidGenesis, "voting grace period must be >=0")
	}

	return nil
}

func validateNetworks(network interface{}) error {
	networks, ok := network.([]NetworkInfo)
	if !ok {
		return fmt.Errorf("invalid parameter type for networks: %T", network)
	}
	for _, n := range networks {
		if n.Name == "" {
			return errorsmod.Wrap(types.ErrInvalidGenesis, "network name cannot be an empty string")
		}

		if !n.Id.IsPositive() {
			return errors.New("network chain id must be positive")
		}
	}

	return nil
}

func validateVotingThreshold(votingThreshold interface{}) error {
	val, ok := votingThreshold.(utils.Threshold)
	if !ok {
		return fmt.Errorf("invalid parameter type for VotingThreshold: %T", votingThreshold)
	}

	if err := val.Validate(); err != nil {
		return errorsmod.Wrap(err, "invalid VotingThreshold")
	}

	return nil
}

func validateMinVoterCount(minVoterCount interface{}) error {
	val, ok := minVoterCount.(int64)
	if !ok {
		return fmt.Errorf("invalid parameter type for MinVoterCount: %T", minVoterCount)
	}

	if val < 1 {
		return errors.New("min voter count must be >=1")
	}

	return nil
}

func validateCommandsGasLimit(commandsGasLimit interface{}) error {
	val, ok := commandsGasLimit.(uint32)
	if !ok {
		return fmt.Errorf("invalid parameter type for commands gas limit: %T", commandsGasLimit)
	}

	if val <= 0 {
		return errors.New("commands gas limit must be >0")
	}

	return nil
}

func validateBurnable(i interface{}) error {
	if err := validateBytes(i); err != nil {
		return err
	}

	if err := validateBurnerCode(i.([]byte)); err != nil {
		return err
	}

	return nil
}

func validateEndBlockerLimit(limit interface{}) error {
	h, ok := limit.(int64)
	if !ok {
		return fmt.Errorf("invalid parameter type for end blocker limit: %T", limit)
	}
	if h <= 0 {
		return errors.New("end blocker limit must be >0")
	}

	return nil
}

func validateTransferLimit(limit interface{}) error {
	h, ok := limit.(uint64)
	if !ok {
		return fmt.Errorf("invalid parameter type for transfer limit: %T", limit)
	}
	if h == 0 {
		return errors.New("transfer limit must be >0")
	}

	return nil
}

func validateCommandBatchSizeLimit(limit interface{}) error {
	val, ok := limit.(uint32)
	if !ok {
		return fmt.Errorf("invalid parameter type for command batch size limit: %T", limit)
	}
	if val == 0 {
		return errors.New("command batch size limit must be >0")
	}
	if val < uint32(CommandBatchDataBaseSize) {
		return fmt.Errorf("command batch size limit must be >= %d", CommandBatchDataBaseSize)
	}

	return nil
}

// Validate checks the validity of the values of the parameter set
func (m Params) Validate() error {
	if err := validateConfirmationHeight(m.ConfirmationHeight); err != nil {
		return err
	}

	if err := validateNetwork(m.Network); err != nil {
		return err
	}

	if err := validateRevoteLockingPeriod(m.RevoteLockingPeriod); err != nil {
		return err
	}

	if err := validateVotingGracePeriod(m.VotingGracePeriod); err != nil {
		return err
	}

	if m.VotingGracePeriod >= m.RevoteLockingPeriod {
		return errors.New("voting grace period must be < revote locking period")
	}

	if err := validateVotingThreshold(m.VotingThreshold); err != nil {
		return err
	}

	if err := validateMinVoterCount(m.MinVoterCount); err != nil {
		return err
	}

	if err := validateCommandsGasLimit(m.CommandsGasLimit); err != nil {
		return err
	}

	// ensure that the network is one of the supported ones
	found := false
	for _, n := range m.Networks {
		if n.Name == m.Network {
			found = true
			break
		}
	}

	if !found {
		return fmt.Errorf("'%s' not part of the network list", m.Network)
	}

	if err := validateBytes(m.TokenCode); err != nil {
		return err
	}

	if err := validateBurnable(m.Burnable); err != nil {
		return err
	}

	if err := validateEndBlockerLimit(m.EndBlockerLimit); err != nil {
		return err
	}

	if err := validateTransferLimit(m.TransferLimit); err != nil {
		return err
	}

	if err := validateCommandBatchSizeLimit(m.CommandBatchSizeLimit); err != nil {
		return err
	}

	return nil
}
