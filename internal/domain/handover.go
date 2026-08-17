package domain

import (
	"errors"
	"time"
)

// HandoverStatus tracks the shift handover lifecycle.
type HandoverStatus string

const (
	HandoverStatusPending      HandoverStatus = "pending"
	HandoverStatusBadgeScanned HandoverStatus = "badge_scanned"
	HandoverStatusVerified     HandoverStatus = "verified"
	HandoverStatusCompleted    HandoverStatus = "completed"
	HandoverStatusBlocked      HandoverStatus = "blocked"
)

var validHandoverTransitions = map[HandoverStatus]map[HandoverStatus]bool{
	HandoverStatusPending:      {HandoverStatusBadgeScanned: true, HandoverStatusBlocked: true},
	HandoverStatusBadgeScanned: {HandoverStatusVerified: true, HandoverStatusBlocked: true},
	HandoverStatusVerified:     {HandoverStatusCompleted: true, HandoverStatusBlocked: true},
	HandoverStatusBlocked:      {HandoverStatusBadgeScanned: true, HandoverStatusVerified: true},
}

// Handover manages the transition between two patrol shifts.
type Handover struct {
	ID                string          `json:"id"`
	OutgoingShiftID   string          `json:"outgoing_shift_id"`
	IncomingShiftID   string          `json:"incoming_shift_id"`
	StationID         string          `json:"station_id"`
	BadgeScanned      bool            `json:"badge_scanned"`
	BadgeToken        string          `json:"badge_token"`
	MaterialChecklist map[string]bool `json:"material_checklist"`
	MissingItems      []string        `json:"missing_items,omitempty"`
	Status            HandoverStatus  `json:"status"`
	CreatedAt         time.Time       `json:"created_at"`
	CompletedAt       *time.Time      `json:"completed_at,omitempty"`
}

// CanTransitionTo checks whether the handover can move to the target status.
func (h *Handover) CanTransitionTo(target HandoverStatus) bool {
	allowed, ok := validHandoverTransitions[h.Status]
	if !ok {
		return false
	}
	return allowed[target]
}

// Transition validates and applies a status change.
func (h *Handover) Transition(target HandoverStatus) error {
	if !h.CanTransitionTo(target) {
		return ErrInvalidHandoverTransition
	}
	h.Status = target
	return nil
}

// UnverifiedMaterials returns material IDs that have not been verified.
func (h *Handover) UnverifiedMaterials() []string {
	var missing []string
	for id, verified := range h.MaterialChecklist {
		if !verified {
			missing = append(missing, id)
		}
	}
	return missing
}

// VerifyMaterial marks a material as verified in the checklist.
func (h *Handover) VerifyMaterial(materialID string, verified bool) error {
	if _, ok := h.MaterialChecklist[materialID]; !ok {
		return ErrMaterialNotInChecklist
	}
	h.MaterialChecklist[materialID] = verified
	return nil
}

// CanComplete checks all preconditions for handover completion.
func (h *Handover) CanComplete() error {
	if !h.BadgeScanned {
		return ErrBadgeNotScanned
	}
	missing := h.UnverifiedMaterials()
	if len(missing) > 0 {
		h.MissingItems = missing
		return ErrMissingMaterials
	}
	return nil
}

// TransferStatus tracks the cross-station resource transfer lifecycle.
type TransferStatus string

const (
	TransferStatusRequested TransferStatus = "requested"
	TransferStatusSignedOne TransferStatus = "signed_one"
	TransferStatusActive    TransferStatus = "active"
	TransferStatusRejected  TransferStatus = "rejected"
)

// SignInfo records a station master's signature on a transfer.
type SignInfo struct {
	MasterID string    `json:"master_id"`
	SignedAt time.Time `json:"signed_at"`
}

// Transfer manages cross-station resource borrowing.
type Transfer struct {
	ID             string         `json:"id"`
	FromStationID  string         `json:"from_station_id"`
	ToStationID    string         `json:"to_station_id"`
	ResourceType   ResourceType   `json:"resource_type"`
	ResourceID     string         `json:"resource_id"`
	RequestedBy    string         `json:"requested_by"`
	FromMasterSign *SignInfo      `json:"from_master_sign,omitempty"`
	ToMasterSign   *SignInfo      `json:"to_master_sign,omitempty"`
	Status         TransferStatus `json:"status"`
	CreatedAt      time.Time      `json:"created_at"`
}

// Sign records a station master's approval. Transfer becomes active only when both masters sign.
func (t *Transfer) Sign(masterID string, isFromMaster bool, now time.Time) error {
	if t.Status == TransferStatusActive || t.Status == TransferStatusRejected {
		return ErrTransferAlreadyResolved
	}
	sig := &SignInfo{MasterID: masterID, SignedAt: now}
	if isFromMaster {
		if t.FromMasterSign != nil {
			return ErrTransferAlreadySigned
		}
		t.FromMasterSign = sig
	} else {
		if t.ToMasterSign != nil {
			return ErrTransferAlreadySigned
		}
		t.ToMasterSign = sig
	}
	if t.FromMasterSign != nil && t.ToMasterSign != nil {
		t.Status = TransferStatusActive
	} else {
		t.Status = TransferStatusSignedOne
	}
	return nil
}

// Reject marks the transfer as rejected by a station master.
func (t *Transfer) Reject(masterID string, now time.Time) error {
	if t.Status == TransferStatusActive || t.Status == TransferStatusRejected {
		return ErrTransferAlreadyResolved
	}
	t.Status = TransferStatusRejected
	return nil
}

var (
	ErrInvalidHandoverTransition = errors.New("invalid handover state transition")
	ErrBadgeNotScanned           = errors.New("badge not scanned")
	ErrMissingMaterials          = errors.New("missing materials in checklist")
	ErrMaterialNotInChecklist    = errors.New("material not in handover checklist")
	ErrTransferAlreadyResolved   = errors.New("transfer already resolved")
	ErrTransferAlreadySigned     = errors.New("transfer already signed by this master")
	ErrTransferNotReady          = errors.New("transfer requires both station masters to sign")
)
