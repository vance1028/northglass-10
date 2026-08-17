package domain

import (
	"errors"
	"sort"
	"time"
)

// ResourceType distinguishes vehicles from drones.
type ResourceType string

const (
	ResourceTypeVehicle ResourceType = "vehicle"
	ResourceTypeDrone   ResourceType = "drone"
)

// ReservationStatus tracks the lifecycle of a resource booking.
type ReservationStatus string

const (
	ReservationStatusWaiting  ReservationStatus = "waiting"
	ReservationStatusActive   ReservationStatus = "active"
	ReservationStatusReleased ReservationStatus = "released"
	ReservationStatusExpired  ReservationStatus = "expired"
)

// Resource is a patrol vehicle or drone that can be reserved by shifts.
type Resource struct {
	ID           string        `json:"id"`
	Type         ResourceType  `json:"type"`
	Name         string        `json:"name"`
	StationID    string        `json:"station_id"`
	Reservations []Reservation `json:"reservations"`
}

// Reservation is a time-windowed booking of a resource by a shift.
type Reservation struct {
	ID          string            `json:"id"`
	ResourceID  string            `json:"resource_id"`
	ShiftID     string            `json:"shift_id"`
	StartTime   time.Time         `json:"start_time"`
	EndTime     time.Time         `json:"end_time"`
	Status      ReservationStatus `json:"status"`
	SubmittedAt time.Time         `json:"submitted_at"`
}

// hasActiveOverlap returns the conflicting active reservation, if any, for the given window.
func (r *Resource) HasActiveOverlap(start, end time.Time) (Reservation, bool) {
	for _, res := range r.Reservations {
		if res.Status != ReservationStatusActive {
			continue
		}
		if start.Before(res.EndTime) && res.StartTime.Before(end) {
			return res, true
		}
	}
	return Reservation{}, false
}

// hasActiveOverlapExcluding checks overlap excluding a specific reservation.
func (r *Resource) hasActiveOverlapExcluding(start, end time.Time, excludeID string) bool {
	for _, res := range r.Reservations {
		if res.Status != ReservationStatusActive || res.ID == excludeID {
			continue
		}
		if start.Before(res.EndTime) && res.StartTime.Before(end) {
			return true
		}
	}
	return false
}

// waitingReservations returns waiting reservations ordered by submission timestamp.
func (r *Resource) waitingReservations() []Reservation {
	var waiting []Reservation
	for _, res := range r.Reservations {
		if res.Status == ReservationStatusWaiting {
			waiting = append(waiting, res)
		}
	}
	sort.Slice(waiting, func(i, j int) bool {
		return waiting[i].SubmittedAt.Before(waiting[j].SubmittedAt)
	})
	return waiting
}

// addReservation appends a reservation to the resource.
func (r *Resource) AddReservation(res Reservation) {
	r.Reservations = append(r.Reservations, res)
}

// setReservationStatus updates the status of a reservation by ID.
func (r *Resource) setReservationStatus(id string, status ReservationStatus) bool {
	for i := range r.Reservations {
		if r.Reservations[i].ID == id {
			r.Reservations[i].Status = status
			return true
		}
	}
	return false
}

// getReservation returns a copy of the reservation by ID.
func (r *Resource) getReservation(id string) (Reservation, bool) {
	for _, res := range r.Reservations {
		if res.ID == id {
			return res, true
		}
	}
	return Reservation{}, false
}

// ReleaseReservation marks the reservation as released and promotes the next eligible waiting one.
// Returns the released reservation and the promoted one (if any).
func (r *Resource) ReleaseReservation(reservationID string) (released Reservation, promoted *Reservation, found bool) {
	for i := range r.Reservations {
		res := &r.Reservations[i]
		if res.ID == reservationID && res.Status == ReservationStatusActive {
			res.Status = ReservationStatusReleased
			released = *res

			waiting := r.waitingReservations()
			for _, w := range waiting {
				if !r.hasActiveOverlapExcluding(w.StartTime, w.EndTime, w.ID) {
					r.setReservationStatus(w.ID, ReservationStatusActive)
					promoted = &w
					break
				}
			}
			return released, promoted, true
		}
	}
	return Reservation{}, nil, false
}

var (
	ErrResourceNotFound    = errors.New("resource not found")
	ErrReservationNotFound = errors.New("reservation not found")
)
