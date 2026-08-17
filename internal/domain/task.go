package domain

import (
	"errors"
	"time"
)

// TaskStatus represents the lifecycle state of a patrol task.
type TaskStatus string

const (
	TaskStatusCreated    TaskStatus = "created"
	TaskStatusDispatched TaskStatus = "dispatched"
	TaskStatusScheduled  TaskStatus = "scheduled"
	TaskStatusInProgress TaskStatus = "in_progress"
	TaskStatusCompleted  TaskStatus = "completed"
	TaskStatusCancelled  TaskStatus = "cancelled"
)

var validTaskTransitions = map[TaskStatus]map[TaskStatus]bool{
	TaskStatusCreated:    {TaskStatusDispatched: true, TaskStatusCancelled: true},
	TaskStatusDispatched: {TaskStatusScheduled: true, TaskStatusCancelled: true},
	TaskStatusScheduled:  {TaskStatusInProgress: true, TaskStatusCancelled: true},
	TaskStatusInProgress: {TaskStatusCompleted: true, TaskStatusCancelled: true},
}

// PatrolTask is a daily patrol mission issued by a station master.
type PatrolTask struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	StationID   string     `json:"station_id"`
	CreatedBy   string     `json:"created_by"`
	Status      TaskStatus `json:"status"`
	ShiftIDs    []string   `json:"shift_ids"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// CanTransitionTo checks whether the task can move to the target status.
func (t *PatrolTask) CanTransitionTo(target TaskStatus) bool {
	allowed, ok := validTaskTransitions[t.Status]
	if !ok {
		return false
	}
	return allowed[target]
}

// Transition validates and applies a status change.
func (t *PatrolTask) Transition(target TaskStatus, now time.Time) error {
	if !t.CanTransitionTo(target) {
		return ErrInvalidTaskTransition
	}
	t.Status = target
	t.UpdatedAt = now
	return nil
}

// ShiftStatus represents the lifecycle state of a patrol shift.
type ShiftStatus string

const (
	ShiftStatusPending    ShiftStatus = "pending"
	ShiftStatusAssigned   ShiftStatus = "assigned"
	ShiftStatusInProgress ShiftStatus = "in_progress"
	ShiftStatusCompleted  ShiftStatus = "completed"
	ShiftStatusHandedOver ShiftStatus = "handed_over"
)

var validShiftTransitions = map[ShiftStatus]map[ShiftStatus]bool{
	ShiftStatusPending:    {ShiftStatusAssigned: true, ShiftStatusInProgress: true},
	ShiftStatusAssigned:   {ShiftStatusInProgress: true},
	ShiftStatusInProgress: {ShiftStatusCompleted: true},
	ShiftStatusCompleted:  {ShiftStatusHandedOver: true},
}

// Shift is a work period assigned to a team leader and rangers under a task.
type Shift struct {
	ID         string      `json:"id"`
	TaskID     string      `json:"task_id"`
	LeaderID   string      `json:"leader_id"`
	RangerIDs  []string    `json:"ranger_ids"`
	StartTime  time.Time   `json:"start_time"`
	EndTime    time.Time   `json:"end_time"`
	Status     ShiftStatus `json:"status"`
	VehicleIDs []string    `json:"vehicle_ids"`
	DroneIDs   []string    `json:"drone_ids"`
	CreatedAt  time.Time   `json:"created_at"`
}

// CanTransitionTo checks whether the shift can move to the target status.
func (s *Shift) CanTransitionTo(target ShiftStatus) bool {
	allowed, ok := validShiftTransitions[s.Status]
	if !ok {
		return false
	}
	return allowed[target]
}

// Transition validates and applies a status change.
func (s *Shift) Transition(target ShiftStatus) error {
	if !s.CanTransitionTo(target) {
		return ErrInvalidShiftTransition
	}
	s.Status = target
	return nil
}

var (
	ErrInvalidTaskTransition  = errors.New("invalid task state transition")
	ErrInvalidShiftTransition = errors.New("invalid shift state transition")
)
