package model

const EventTransferReceived = "transfer.received"

type TransferReceived struct {
	OperationID  int64  `json:"operation_id"`
	CustomerID   int64  `json:"customer_id"`
	AmountMinor  int64  `json:"amount_minor"`
	CurrencyCode string `json:"currency_code"`
}
