package rpc

import (
	"context"
	"errors"
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum/common"
)

// LazyClient is a JSON-RPC client whose underlying client is created on first use.
// If creating the underlying client fails, the call returns the error and creation is attempted again on the next call,
// so an endpoint that is unreachable when vald starts is picked up as soon as it becomes available.
type LazyClient struct {
	newClient func() (Client, error)

	mu     sync.Mutex
	client Client
	closed bool
}

// NewLazyClient returns a client that creates its underlying client with newClient the first time it is needed
func NewLazyClient(newClient func() (Client, error)) *LazyClient {
	return &LazyClient{newClient: newClient}
}

// Connect creates the underlying client if it has not been created yet
func (c *LazyClient) Connect() error {
	_, err := c.get()
	return err
}

func (c *LazyClient) get() (Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, errors.New("client is closed")
	}

	if c.client != nil {
		return c.client, nil
	}

	client, err := c.newClient()
	if err != nil {
		return nil, err
	}

	c.client = client
	return client, nil
}

// TransactionReceipts returns transaction receipts for the given transaction hashes
func (c *LazyClient) TransactionReceipts(ctx context.Context, txHashes []common.Hash) ([]TxReceiptResult, error) {
	client, err := c.get()
	if err != nil {
		return nil, err
	}

	return client.TransactionReceipts(ctx, txHashes)
}

// HeaderByNumber returns the block header for the given block number
func (c *LazyClient) HeaderByNumber(ctx context.Context, number *big.Int) (*Header, error) {
	client, err := c.get()
	if err != nil {
		return nil, err
	}

	return client.HeaderByNumber(ctx, number)
}

// LatestFinalizedBlockNumber returns the latest finalized block number
func (c *LazyClient) LatestFinalizedBlockNumber(ctx context.Context, confirmations uint64) (*big.Int, error) {
	client, err := c.get()
	if err != nil {
		return nil, err
	}

	return client.LatestFinalizedBlockNumber(ctx, confirmations)
}

// Close closes the underlying client if it has been created, and prevents it from being created afterwards
func (c *LazyClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.closed = true
	if c.client != nil {
		c.client.Close()
	}
}
