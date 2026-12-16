package rpc_test

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/assert"

	"github.com/axelarnetwork/axelar-core/vald/evm/rpc"
	"github.com/axelarnetwork/axelar-core/vald/evm/rpc/mock"
)

func TestLazyClient(t *testing.T) {
	errUnreachable := errors.New("connection refused")

	newClientMock := func() *mock.ClientMock {
		return &mock.ClientMock{
			TransactionReceiptsFunc: func(context.Context, []common.Hash) ([]rpc.TxReceiptResult, error) {
				return []rpc.TxReceiptResult{}, nil
			},
			HeaderByNumberFunc: func(_ context.Context, number *big.Int) (*rpc.Header, error) {
				return &rpc.Header{}, nil
			},
			LatestFinalizedBlockNumberFunc: func(context.Context, uint64) (*big.Int, error) {
				return big.NewInt(42), nil
			},
			CloseFunc: func() {},
		}
	}

	t.Run("does not connect until it is needed", func(t *testing.T) {
		attempts := 0
		rpc.NewLazyClient(func() (rpc.Client, error) {
			attempts++
			return newClientMock(), nil
		})

		assert.Zero(t, attempts)
	})

	t.Run("returns the connection error and retries on the next call until it succeeds", func(t *testing.T) {
		attempts := 0
		underlying := newClientMock()
		client := rpc.NewLazyClient(func() (rpc.Client, error) {
			attempts++
			if attempts < 3 {
				return nil, errUnreachable
			}
			return underlying, nil
		})

		assert.ErrorIs(t, client.Connect(), errUnreachable)

		_, err := client.LatestFinalizedBlockNumber(context.Background(), 0)
		assert.ErrorIs(t, err, errUnreachable)
		assert.Empty(t, underlying.LatestFinalizedBlockNumberCalls())

		blockNumber, err := client.LatestFinalizedBlockNumber(context.Background(), 0)
		assert.NoError(t, err)
		assert.Equal(t, big.NewInt(42), blockNumber)
		assert.Equal(t, 3, attempts)

		_, err = client.TransactionReceipts(context.Background(), []common.Hash{{}})
		assert.NoError(t, err)
		_, err = client.HeaderByNumber(context.Background(), big.NewInt(1))
		assert.NoError(t, err)

		assert.Equal(t, 3, attempts, "a connected client must not reconnect")
		assert.Len(t, underlying.LatestFinalizedBlockNumberCalls(), 1)
		assert.Len(t, underlying.TransactionReceiptsCalls(), 1)
		assert.Len(t, underlying.HeaderByNumberCalls(), 1)
	})

	t.Run("every method surfaces the connection error", func(t *testing.T) {
		client := rpc.NewLazyClient(func() (rpc.Client, error) { return nil, errUnreachable })

		_, err := client.TransactionReceipts(context.Background(), []common.Hash{{}})
		assert.ErrorIs(t, err, errUnreachable)
		_, err = client.HeaderByNumber(context.Background(), big.NewInt(1))
		assert.ErrorIs(t, err, errUnreachable)
		_, err = client.LatestFinalizedBlockNumber(context.Background(), 0)
		assert.ErrorIs(t, err, errUnreachable)
	})

	t.Run("concurrent calls create a single client", func(t *testing.T) {
		var mu sync.Mutex
		attempts := 0
		client := rpc.NewLazyClient(func() (rpc.Client, error) {
			mu.Lock()
			defer mu.Unlock()
			attempts++
			return newClientMock(), nil
		})

		var wg sync.WaitGroup
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := client.LatestFinalizedBlockNumber(context.Background(), 0)
				assert.NoError(t, err)
			}()
		}
		wg.Wait()

		assert.Equal(t, 1, attempts)
	})

	t.Run("close closes the connected client", func(t *testing.T) {
		underlying := newClientMock()
		client := rpc.NewLazyClient(func() (rpc.Client, error) { return underlying, nil })

		assert.NoError(t, client.Connect())
		client.Close()

		assert.Len(t, underlying.CloseCalls(), 1)
		_, err := client.LatestFinalizedBlockNumber(context.Background(), 0)
		assert.Error(t, err)
	})

	t.Run("close before connecting prevents connecting afterwards", func(t *testing.T) {
		attempts := 0
		client := rpc.NewLazyClient(func() (rpc.Client, error) {
			attempts++
			return newClientMock(), nil
		})

		client.Close()

		assert.Error(t, client.Connect())
		assert.Zero(t, attempts)
	})
}
