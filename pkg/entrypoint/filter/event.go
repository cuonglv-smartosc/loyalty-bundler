package filter

import (
	"context"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stackup-wallet/stackup-bundler/pkg/entrypoint"
)

const (
	// maxBlocksPerBatch is the maximum number of blocks to query per batch
	// RPC proxy có giới hạn nhỏ (khoảng 8-10 blocks), sử dụng 8 để an toàn
	maxBlocksPerBatch = 8
	// maxTotalBlocks is the maximum total blocks to search (1000 batches * 8 blocks = 8000 blocks)
	maxTotalBlocks = 8000
)

// filterUserOperationEventInRange filters events in a specific block range
func filterUserOperationEventInRange(
	ep *entrypoint.Entrypoint,
	startBlock uint64,
	endBlock uint64,
	userOpHash common.Hash,
) (*entrypoint.EntrypointUserOperationEventIterator, error) {
	return ep.FilterUserOperationEvent(
		&bind.FilterOpts{Start: startBlock, End: &endBlock},
		[][32]byte{userOpHash},
		[]common.Address{},
		[]common.Address{},
	)
}

// findUserOperationEventInBatches queries events in batches and returns the matching event
// This works around RPC proxy limitations that don't support large block ranges
func findUserOperationEventInBatches(
	eth *ethclient.Client,
	userOpHash string,
	entryPoint common.Address,
) (*entrypoint.EntrypointUserOperationEvent, error) {
	ep, err := entrypoint.NewEntrypoint(entryPoint, eth)
	if err != nil {
		return nil, err
	}
	bn, err := eth.BlockNumber(context.Background())
	if err != nil {
		return nil, err
	}

	targetHash := common.HexToHash(userOpHash)
	currentEnd := bn
	maxStartBlock := uint64(0)
	if bn > maxTotalBlocks {
		maxStartBlock = bn - maxTotalBlocks
	}

	// Query batches from latest backwards
	for currentEnd > maxStartBlock {
		var startBlock uint64
		if currentEnd > maxBlocksPerBatch {
			startBlock = currentEnd - maxBlocksPerBatch
		} else {
			startBlock = 0
		}

		// Query this batch
		it, err := filterUserOperationEventInRange(ep, startBlock, currentEnd, targetHash)
		if err != nil {
			// If error, try next batch (might be range too large or other issue)
			currentEnd = startBlock
			if currentEnd == 0 {
				break
			}
			continue
		}

		// Iterate through events in this batch
		for it.Next() {
			// Check if this event matches the requested userOpHash
			// it.Event.UserOpHash is already [32]byte, convert to common.Hash for comparison
			eventHashCommon := common.BytesToHash(it.Event.UserOpHash[:])

			if eventHashCommon == targetHash {
				// Found matching event, return it
				// Create a copy since iterator will be closed
				event := *it.Event
				it.Close()
				return &event, nil
			}
		}

		// Close iterator before moving to next batch
		it.Close()

		// Move to next batch (backwards)
		currentEnd = startBlock
		if currentEnd == 0 {
			break
		}
	}

	// Not found in any batch
	return nil, nil
}

// filterUserOperationEvent maintains backward compatibility
// For RPC proxies with limitations, it uses pagination internally
func filterUserOperationEvent(
	eth *ethclient.Client,
	userOpHash string,
	entryPoint common.Address,
) (*entrypoint.EntrypointUserOperationEventIterator, error) {
	ep, err := entrypoint.NewEntrypoint(entryPoint, eth)
	if err != nil {
		return nil, err
	}
	bn, err := eth.BlockNumber(context.Background())
	if err != nil {
		return nil, err
	}

	// Fallback: query single small batch (for backward compatibility)
	// Note: Pagination is handled in GetUserOperationReceipt via findUserOperationEventInBatches
	startBlk := uint64(0)
	if bn > maxBlocksPerBatch {
		startBlk = bn - maxBlocksPerBatch
	}

	return ep.FilterUserOperationEvent(
		&bind.FilterOpts{Start: startBlk, End: &bn},
		[][32]byte{common.HexToHash(userOpHash)},
		[]common.Address{},
		[]common.Address{},
	)
}
