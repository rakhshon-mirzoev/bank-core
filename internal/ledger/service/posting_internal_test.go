package service

import (
	"errors"
	"maps"
	"testing"

	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
)

func ptr(v int64) *int64 { return &v }

const (
	cashTJS     = 1
	cashUSD     = 2
	customerTJS = 10
	customerUSD = 11
)

var testAccounts = map[int64]model.Account{
	cashTJS:     {ID: cashTJS, CurrencyCode: "TJS", NormalSide: model.SideDebit},
	cashUSD:     {ID: cashUSD, CurrencyCode: "USD", NormalSide: model.SideDebit},
	customerTJS: {ID: customerTJS, CurrencyCode: "TJS", NormalSide: model.SideCredit, CustomerAccountID: ptr(100)},
	customerUSD: {ID: customerUSD, CurrencyCode: "USD", NormalSide: model.SideCredit, CustomerAccountID: ptr(101)},
}

func entry(account int64, side model.Side, amount int64) model.Entry {
	return model.Entry{LedgerAccountID: account, Side: side, AmountMinor: amount}
}

func TestValidateEntries(t *testing.T) {
	valid := entry(cashTJS, model.SideDebit, 100)
	tests := []struct {
		name    string
		entries []model.Entry
		want    error
	}{
		{"nil", nil, model.ErrNoEntries},
		{"single", []model.Entry{valid}, model.ErrNoEntries},
		{"zero amount", []model.Entry{valid, entry(customerTJS, model.SideCredit, 0)}, model.ErrInvalidAmount},
		{"negative amount", []model.Entry{valid, entry(customerTJS, model.SideCredit, -100)}, model.ErrInvalidAmount},
		{"over limit", []model.Entry{valid, entry(customerTJS, model.SideCredit, model.MaxAmountMinor+1)}, model.ErrInvalidAmount},
		{"bad side", []model.Entry{valid, entry(customerTJS, "debet", 100)}, model.ErrInvalidSide},
		{"ok", []model.Entry{valid, entry(customerTJS, model.SideCredit, 100)}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateEntries(tt.entries); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestCheckBalanced(t *testing.T) {
	tests := []struct {
		name    string
		entries []model.Entry
		want    error
	}{
		{"deposit", []model.Entry{
			entry(cashTJS, model.SideDebit, 100),
			entry(customerTJS, model.SideCredit, 100),
		}, nil},
		{"debit exceeds credit", []model.Entry{
			entry(cashTJS, model.SideDebit, 100),
			entry(customerTJS, model.SideCredit, 99),
		}, model.ErrUnbalanced},
		{"total zero across currencies", []model.Entry{
			entry(customerUSD, model.SideDebit, 100),
			entry(customerTJS, model.SideCredit, 100),
		}, model.ErrUnbalanced},
		{"each currency balanced", []model.Entry{
			entry(customerUSD, model.SideDebit, 100),
			entry(cashUSD, model.SideCredit, 100),
			entry(cashTJS, model.SideDebit, 1090),
			entry(customerTJS, model.SideCredit, 1090),
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := checkBalanced(tt.entries, testAccounts); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestCheckAccountsExist(t *testing.T) {
	entries := []model.Entry{entry(cashTJS, model.SideDebit, 1), entry(999, model.SideCredit, 1)}
	if err := checkAccountsExist(entries, testAccounts); !errors.Is(err, model.ErrAccountNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestAccountIDs(t *testing.T) {
	got := accountIDs([]model.Entry{entry(customerTJS, model.SideCredit, 1), entry(cashTJS, model.SideDebit, 1), entry(customerTJS, model.SideCredit, 1)})
	if len(got) != 2 || got[0] != cashTJS || got[1] != customerTJS {
		t.Fatalf("got %v", got)
	}
}

func TestBalanceDeltas(t *testing.T) {
	tests := []struct {
		name    string
		entries []model.Entry
		want    map[int64]int64
	}{
		{"credit to customer increases", []model.Entry{
			entry(cashTJS, model.SideDebit, 100),
			entry(customerTJS, model.SideCredit, 100),
		}, map[int64]int64{100: 100}},
		{"debit from customer decreases", []model.Entry{
			entry(customerTJS, model.SideDebit, 40),
			entry(cashTJS, model.SideCredit, 40),
		}, map[int64]int64{100: -40}},
		{"same account entries are summed", []model.Entry{
			entry(customerTJS, model.SideCredit, 100),
			entry(customerTJS, model.SideDebit, 30),
			entry(cashTJS, model.SideDebit, 70),
		}, map[int64]int64{100: 70}},
		{"system accounts only", []model.Entry{
			entry(cashTJS, model.SideDebit, 100),
			entry(cashTJS, model.SideCredit, 100),
		}, map[int64]int64{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := balanceDeltas(tt.entries, testAccounts); !maps.Equal(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
