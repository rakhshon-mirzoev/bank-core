package service

import (
	"errors"
	"math/big"
	"testing"

	ledgermodel "github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
	"github.com/rakhshon-mirzoev/bank-core/internal/operations/model"
)

func TestConvert(t *testing.T) {
	tests := []struct {
		name    string
		convert func(int64, *big.Rat) (int64, error)
		amount  int64
		rate    string
		want    int64
		wantErr error
	}{
		{"1060 TJS to USD", convertFromTJS, 106000, "10.60", 10000, nil},
		{"100 USD to TJS", convertToTJS, 10000, "10.50", 105000, nil},
		{"100 TJS to USD rounds down", convertFromTJS, 10000, "10.60", 943, nil},
		{"0.99 RUB to TJS rounds down", convertToTJS, 99, "0.13", 12, nil},
		{"less than one cent", convertFromTJS, 10, "10.60", 0, model.ErrAmountTooSmall},
		{"result is too big", convertToTJS, ledgermodel.MaxAmountMinor, "10.50", 0, model.ErrInvalidAmount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rate, ok := new(big.Rat).SetString(tt.rate)
			if !ok {
				t.Fatalf("bad rate %q", tt.rate)
			}
			got, err := tt.convert(tt.amount, rate)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
}
