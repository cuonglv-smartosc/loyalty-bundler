package simulation

import (
	"github.com/ethereum/go-ethereum/common"
	"github.com/stackup-wallet/stackup-bundler/pkg/tracer"
	"github.com/stackup-wallet/stackup-bundler/pkg/userop"
)

type knownEntity map[string]struct {
	Address  common.Address
	Info     tracer.NumberLevelInfo
	IsStaked bool
}

func newKnownEntity(
	op *userop.UserOperation,
	res *tracer.BundlerCollectorReturn,
	stakes EntityStakes,
) (knownEntity, error) {
	// if len(res.NumberLevels) != 3 {
	// 	fmt.Println(res.NumberLevels)
	// 	return nil, fmt.Errorf("unexpected NumberLevels length in tracing result: %d", len(res.NumberLevels))
	// }

	var (
		factoryInfo   tracer.NumberLevelInfo
		accountInfo   tracer.NumberLevelInfo
		paymasterInfo tracer.NumberLevelInfo
	)

	if len(res.NumberLevels) > 0 {
		factoryInfo = res.NumberLevels[0]
	}

	if len(res.NumberLevels) > 1 {
		accountInfo = res.NumberLevels[1]
	}

	if len(res.NumberLevels) > 2 {
		paymasterInfo = res.NumberLevels[2]
	}

	return knownEntity{
		"factory": {
			Address:  op.GetFactory(),
			Info:     factoryInfo,
			IsStaked: stakes[op.GetFactory()] != nil && stakes[op.GetFactory()].Staked,
		},
		"account": {
			Address:  op.Sender,
			Info:     accountInfo,
			IsStaked: stakes[op.Sender] != nil && stakes[op.Sender].Staked,
		},
		"paymaster": {
			Address:  op.GetPaymaster(),
			Info:     paymasterInfo,
			IsStaked: stakes[op.GetPaymaster()] != nil && stakes[op.GetPaymaster()].Staked,
		},
	}, nil
}

func addr2KnownEntity(op *userop.UserOperation, addr common.Address) string {
	if addr == op.GetFactory() {
		return "factory"
	} else if addr == op.Sender {
		return "account"
	} else if addr == op.GetPaymaster() {
		return "paymaster"
	} else {
		return addr.String()
	}
}
