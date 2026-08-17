package domain

import (
	"errors"
	"time"
)

// MaterialTxnType distinguishes requisitions from returns.
type MaterialTxnType string

const (
	MaterialTxnRequisition MaterialTxnType = "requisition"
	MaterialTxnReturn      MaterialTxnType = "return"
)

// MaterialTransaction records a single requisition or return of material.
type MaterialTransaction struct {
	ID         string          `json:"id"`
	MaterialID string          `json:"material_id"`
	ShiftID    string          `json:"shift_id"`
	Type       MaterialTxnType `json:"type"`
	Quantity   int             `json:"quantity"`
	Timestamp  time.Time       `json:"timestamp"`
}

// Material is a stock-kept supply item at a station.
type Material struct {
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	SKU          string                `json:"sku"`
	StationID    string                `json:"station_id"`
	Quantity     int                   `json:"quantity"`
	Transactions []MaterialTransaction `json:"transactions"`
}

// Requisition deducts quantity if sufficient stock exists.
func (m *Material) Requisition(txn MaterialTransaction) error {
	if txn.Quantity <= 0 {
		return ErrInvalidQuantity
	}
	if m.Quantity < txn.Quantity {
		return ErrInsufficientMaterial
	}
	m.Quantity -= txn.Quantity
	m.Transactions = append(m.Transactions, txn)
	return nil
}

// Return adds quantity back to stock.
func (m *Material) Return(txn MaterialTransaction) error {
	if txn.Quantity <= 0 {
		return ErrInvalidQuantity
	}
	m.Quantity += txn.Quantity
	m.Transactions = append(m.Transactions, txn)
	return nil
}

var (
	ErrInsufficientMaterial = errors.New("insufficient material quantity")
	ErrInvalidQuantity      = errors.New("quantity must be positive")
)
