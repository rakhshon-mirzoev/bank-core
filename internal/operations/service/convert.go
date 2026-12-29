package service

import (
	"math/big"

	ledgermodel "github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

func convertFromTJS(amountMinor int64, sellRate *big.Rat) (int64, error) {
	amount := new(big.Rat).SetInt64(amountMinor)
	return roundDown(amount.Quo(amount, sellRate))
}

func convertToTJS(amountMinor int64, buyRate *big.Rat) (int64, error) {
	amount := new(big.Rat).SetInt64(amountMinor)
	return roundDown(amount.Mul(amount, buyRate))
}

func roundDown(amount *big.Rat) (int64, error) {
	whole := new(big.Int).Quo(amount.Num(), amount.Denom())
	if whole.Sign() <= 0 {
		return 0, model.ErrAmountTooSmall
	}
	if whole.Cmp(big.NewInt(ledgermodel.MaxAmountMinor)) > 0 {
		return 0, model.ErrInvalidAmount
	}
	return whole.Int64(), nil
}
