package transaction

import (
	bytesPkg "bytes"
	"context"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/stackup-wallet/stackup-bundler/pkg/entrypoint"
	"github.com/stackup-wallet/stackup-bundler/pkg/entrypoint/reverts"
	"github.com/stackup-wallet/stackup-bundler/pkg/signer"
	"github.com/stackup-wallet/stackup-bundler/pkg/userop"
)

func toAbiType(batch []*userop.UserOperation) []entrypoint.UserOperation {
	ops := []entrypoint.UserOperation{}
	for _, op := range batch {
		ops = append(ops, entrypoint.UserOperation(*op))
	}

	return ops
}

// EstimateHandleOpsGas returns a gas estimate required to call handleOps() with a given batch. A failed call
// will return the cause of the revert.
func EstimateHandleOpsGas(
	eoa *signer.EOA,
	eth *ethclient.Client,
	chainID *big.Int,
	entryPoint common.Address,
	batch []*userop.UserOperation,
	beneficiary common.Address,
) (gas uint64, revert *reverts.FailedOpRevert, err error) {
	ep, err := entrypoint.NewEntrypoint(entryPoint, eth)
	if err != nil {
		return 0, nil, err
	}

	// Calculate gas from UserOp parameters to use as a fixed gas limit.
	// This avoids eth_estimateGas which can fail on chains where the EntryPoint's
	// _executeUserOp catch block triggers INVALID_RETURN_DATA_BUFFER_ACCESS during
	// the binary search with insufficient gas.
	var totalGas uint64
	for _, op := range batch {
		opGas := op.CallGasLimit.Uint64() +
			op.VerificationGasLimit.Uint64()*3 +
			op.PreVerificationGas.Uint64()
		totalGas += opGas
	}
	// Add overhead for EntryPoint processing (validation loop, compensate, etc.)
	totalGas += uint64(len(batch))*50000 + 100000

	auth, err := bind.NewKeyedTransactorWithChainID(eoa.PrivateKey, chainID)
	if err != nil {
		return 0, nil, err
	}
	auth.GasLimit = totalGas
	auth.NoSend = true
	// Force legacy tx to avoid calling eth_maxPriorityFeePerGas on chains that don't support EIP-1559.
	auth.GasPrice, _ = eth.SuggestGasPrice(context.Background())
	if auth.GasPrice == nil {
		auth.GasPrice = big.NewInt(0)
	}

	tx, err := ep.HandleOps(auth, toAbiType(batch), beneficiary)
	if err != nil {
		revert, rErr := reverts.NewFailedOp(err)
		if rErr != nil {
			return 0, nil, err
		}
		return 0, revert, nil
	}

	est, err := eth.EstimateGas(context.Background(), ethereum.CallMsg{
		From:       eoa.Address,
		To:         tx.To(),
		Gas:        0,
		GasPrice:   tx.GasPrice(),
		GasFeeCap:  tx.GasFeeCap(),
		GasTipCap:  tx.GasTipCap(),
		Value:      tx.Value(),
		Data:       tx.Data(),
		AccessList: tx.AccessList(),
	})
	if err != nil {
		// If eth_estimateGas fails (e.g. INVALID_RETURN_DATA_BUFFER_ACCESS on some chains),
		// fall back to the calculated gas from UserOp parameters.
		revert, rErr := reverts.NewFailedOp(err)
		if rErr != nil {
			// Not a FailedOp revert — use calculated gas as fallback.
			return totalGas, nil, nil
		}
		return 0, revert, nil
	}

	return est, nil, nil
}

// HandleOps calls handleOps() on the EntryPoint with a given batch, gas limit, and tip. A failed call will
// return the cause of the revert.
func HandleOps(
	eoa *signer.EOA,
	eth *ethclient.Client,
	chainID *big.Int,
	entryPoint common.Address,
	batch []*userop.UserOperation,
	beneficiary common.Address,
	gas uint64,
	eip1559Supported bool,
) (txn *types.Transaction, revert *reverts.FailedOpRevert, err error) {
	ep, err := entrypoint.NewEntrypoint(entryPoint, eth)
	if err != nil {
		return nil, nil, err
	}

	auth, err := bind.NewKeyedTransactorWithChainID(eoa.PrivateKey, chainID)
	if err != nil {
		return nil, nil, err
	}
	auth.GasLimit = gas

	if eip1559Supported {
		tip, err := eth.SuggestGasTipCap(context.Background())
		if err != nil {
			return nil, nil, err
		}
		auth.GasTipCap = tip
	} else {
		// Force legacy tx to avoid calling eth_maxPriorityFeePerGas on chains that don't support EIP-1559.
		auth.GasPrice, _ = eth.SuggestGasPrice(context.Background())
		if auth.GasPrice == nil {
			auth.GasPrice = big.NewInt(0)
		}
	}

	txn, err = ep.HandleOps(auth, toAbiType(batch), beneficiary)
	if err != nil {
		revert, err := reverts.NewFailedOp(err)
		if err != nil {
			return nil, nil, err
		}
		return nil, revert, nil
	}

	return txn, nil, nil
}

// CreateRawHandleOps returns a raw transaction string that calls handleOps() on the EntryPoint with a given
// batch, gas limit, and tip.
func CreateRawHandleOps(
	eoa *signer.EOA,
	eth *ethclient.Client,
	chainID *big.Int,
	entryPoint common.Address,
	batch []*userop.UserOperation,
	beneficiary common.Address,
	gas uint64,
	baseFee *big.Int,
) (string, error) {
	ep, err := entrypoint.NewEntrypoint(entryPoint, eth)
	if err != nil {
		return "", err
	}
	tip, err := eth.SuggestGasTipCap(context.Background())
	if err != nil {
		return "", err
	}

	auth, err := bind.NewKeyedTransactorWithChainID(eoa.PrivateKey, chainID)
	if err != nil {
		return "", err
	}
	auth.GasLimit = gas
	auth.GasTipCap = tip
	auth.GasFeeCap = big.NewInt(0).Add(baseFee, tip)
	auth.NoSend = true
	tx, err := ep.HandleOps(auth, toAbiType(batch), beneficiary)
	if err != nil {
		return "", err
	}

	ts := types.Transactions{tx}
	rawTxBytes := new(bytesPkg.Buffer)
	ts.EncodeIndex(0, rawTxBytes)
	return hexutil.Encode(rawTxBytes.Bytes()), nil
}
