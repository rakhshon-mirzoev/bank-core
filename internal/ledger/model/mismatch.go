package model

// Mismatch — счёт, у которого сохранённый баланс не равен сумме проводок.
type Mismatch struct {
	AccountID    int64
	BalanceMinor int64
	PostedMinor  int64
}

// Report — итог сверки.
type Report struct {
	Mismatches           []Mismatch
	BrokenOperations     []int64
	UnbalancedCurrencies []string
}

func (r Report) OK() bool {
	return len(r.Mismatches) == 0 && len(r.BrokenOperations) == 0 && len(r.UnbalancedCurrencies) == 0
}
