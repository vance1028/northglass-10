package domain

import (
	"errors"
	"time"
)

// IncidentType categorises the nature of a reported event.
type IncidentType string

const (
	IncidentTypeFire     IncidentType = "fire"
	IncidentTypePoaching IncidentType = "poaching"
	IncidentTypeNormal   IncidentType = "normal"
)

// IncidentSeverity drives escalation urgency.
type IncidentSeverity string

const (
	IncidentSeverityCritical IncidentSeverity = "critical"
	IncidentSeverityNormal   IncidentSeverity = "normal"
)

// IncidentStatus tracks the review lifecycle of an event report.
type IncidentStatus string

const (
	IncidentStatusReported     IncidentStatus = "reported"
	IncidentStatusAcknowledged IncidentStatus = "acknowledged"
	IncidentStatusReviewed     IncidentStatus = "reviewed"
	IncidentStatusEscalated    IncidentStatus = "escalated"
)

// Incident is a report filed during a patrol shift.
type Incident struct {
	ID           string           `json:"id"`
	ClientID     string           `json:"client_id"`
	ShiftID      string           `json:"shift_id"`
	ReporterID   string           `json:"reporter_id"`
	StationID    string           `json:"station_id"`
	Type         IncidentType     `json:"type"`
	Severity     IncidentSeverity `json:"severity"`
	Description  string           `json:"description"`
	Location     string           `json:"location"`
	ReportedAt   time.Time        `json:"reported_at"`
	ReceivedAt   time.Time        `json:"received_at"`
	Status       IncidentStatus   `json:"status"`
	ReviewerID   string           `json:"reviewer_id"`
	ReviewedAt   *time.Time       `json:"reviewed_at,omitempty"`
	ReviewResult string           `json:"review_result"`
	Escalated    bool             `json:"escalated"`
	Offline      bool             `json:"offline"`
	Deadline     *time.Time       `json:"deadline,omitempty"`
}

// IsCritical returns true for fire and poaching incidents that require immediate escalation.
func (i *Incident) IsCritical() bool {
	return i.Type == IncidentTypeFire || i.Type == IncidentTypePoaching
}

// SetDeadline calculates the review deadline based on incident severity.
func (i *Incident) SetDeadline(now time.Time, fireSLA, normalSLA time.Duration) {
	sla := normalSLA
	if i.IsCritical() {
		sla = fireSLA
	}
	dl := now.Add(sla)
	i.Deadline = &dl
}

// IsOverdue checks if the incident has passed its review deadline without being resolved.
func (i *Incident) IsOverdue(now time.Time) bool {
	if i.Status == IncidentStatusReviewed || i.Status == IncidentStatusEscalated {
		return false
	}
	if i.Deadline == nil {
		return false
	}
	return !now.Before(*i.Deadline)
}

// Acknowledge marks the incident as acknowledged by a reviewer.
func (i *Incident) Acknowledge(reviewerID string) error {
	if i.Status != IncidentStatusReported {
		return ErrInvalidIncidentTransition
	}
	i.Status = IncidentStatusAcknowledged
	i.ReviewerID = reviewerID
	return nil
}

// Review marks the incident as reviewed with a result.
func (i *Incident) Review(reviewerID, result string, now time.Time) error {
	if i.Status != IncidentStatusReported && i.Status != IncidentStatusAcknowledged {
		return ErrInvalidIncidentTransition
	}
	i.Status = IncidentStatusReviewed
	i.ReviewerID = reviewerID
	i.ReviewResult = result
	i.ReviewedAt = &now
	return nil
}

// Escalate forces the incident into the escalated state.
func (i *Incident) Escalate(now time.Time) {
	if i.Status == IncidentStatusReviewed || i.Status == IncidentStatusEscalated {
		return
	}
	i.Status = IncidentStatusEscalated
	i.Escalated = true
	i.ReviewedAt = &now
}

var ErrInvalidIncidentTransition = errors.New("invalid incident state transition")
