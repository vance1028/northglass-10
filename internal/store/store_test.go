package store

import (
	"testing"
	"time"

	"patrolstation/internal/domain"
)

func TestStore_TaskLifecycle(t *testing.T) {
	s := New("")
	now := time.Date(2026, 8, 16, 8, 0, 0, 0, time.UTC)
	task := &domain.PatrolTask{
		ID:        "task-1",
		Title:     "Daily Patrol",
		StationID: "station-north",
		Status:    domain.TaskStatusCreated,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.SaveTask(task); err != nil {
		t.Fatalf("SaveTask: %v", err)
	}

	got, err := s.GetTask("task-1")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.Title != "Daily Patrol" {
		t.Fatalf("title = %q, want %q", got.Title, "Daily Patrol")
	}

	err = s.UpdateTask("task-1", func(t *domain.PatrolTask) error {
		return t.Transition(domain.TaskStatusDispatched, now.Add(time.Hour))
	})
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	got, _ = s.GetTask("task-1")
	if got.Status != domain.TaskStatusDispatched {
		t.Fatalf("status = %q, want %q", got.Status, domain.TaskStatusDispatched)
	}

	if _, err := s.GetTask("nonexistent"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if err := s.UpdateTask("nonexistent", func(t *domain.PatrolTask) error { return nil }); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound for update, got %v", err)
	}
}

func TestStore_ResourceReservationConflict(t *testing.T) {
	s := New("")
	resource := &domain.Resource{
		ID:        "vehicle-1",
		Type:      domain.ResourceTypeVehicle,
		Name:      "Patrol Truck A",
		StationID: "station-north",
	}
	_ = s.SaveResource(resource)

	t1 := time.Date(2026, 8, 16, 8, 0, 0, 0, time.UTC)
	t2 := t1.Add(2 * time.Hour)
	t3 := t1.Add(1 * time.Hour) // overlaps with first
	t4 := t1.Add(3 * time.Hour)

	res1 := domain.Reservation{
		ID:          "rsv-1",
		ResourceID:  "vehicle-1",
		ShiftID:     "shift-a",
		StartTime:   t1,
		EndTime:     t2,
		SubmittedAt: t1,
	}
	created, conflict, err := s.TryReserveResource(res1)
	if err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if conflict != nil {
		t.Fatalf("first reserve should not conflict")
	}
	if created.Status != domain.ReservationStatusActive {
		t.Fatalf("first reserve status = %q, want active", created.Status)
	}

	res2 := domain.Reservation{
		ID:          "rsv-2",
		ResourceID:  "vehicle-1",
		ShiftID:     "shift-b",
		StartTime:   t3,
		EndTime:     t4,
		SubmittedAt: t1.Add(time.Second),
	}
	created2, conflict2, err := s.TryReserveResource(res2)
	if err != nil {
		t.Fatalf("second reserve: %v", err)
	}
	if conflict2 == nil {
		t.Fatalf("second reserve should conflict")
	}
	if conflict2.ID != "rsv-1" {
		t.Fatalf("conflict ID = %q, want rsv-1", conflict2.ID)
	}
	if created2.Status != domain.ReservationStatusWaiting {
		t.Fatalf("second reserve status = %q, want waiting", created2.Status)
	}
}

func TestStore_IncidentPersistence(t *testing.T) {
	s := New("")
	reportedAt := time.Date(2026, 8, 16, 9, 0, 0, 0, time.UTC)
	inc := &domain.Incident{
		ID:         "inc-1",
		ClientID:   "client-abc",
		ShiftID:    "shift-1",
		Type:       domain.IncidentTypeFire,
		ReportedAt: reportedAt,
		Status:     domain.IncidentStatusReported,
	}
	if err := s.SaveIncident(inc); err != nil {
		t.Fatalf("SaveIncident: %v", err)
	}

	got, err := s.GetIncident("inc-1")
	if err != nil {
		t.Fatalf("GetIncident: %v", err)
	}
	if got.Type != domain.IncidentTypeFire {
		t.Fatalf("type = %q, want fire", got.Type)
	}

	found, ok := s.GetIncidentByClientID("client-abc")
	if !ok {
		t.Fatalf("GetIncidentByClientID should find client-abc")
	}
	if found.ID != "inc-1" {
		t.Fatalf("client ID lookup returned wrong incident: %s", found.ID)
	}

	if _, ok := s.GetIncidentByClientID("nonexistent"); ok {
		t.Fatalf("GetIncidentByClientID should not find nonexistent")
	}

	list := s.ListIncidents()
	if len(list) != 1 {
		t.Fatalf("ListIncidents count = %d, want 1", len(list))
	}
}

func TestStore_IdempotencyKey(t *testing.T) {
	s := New("")
	if _, ok := s.GetIdempotency("key-1"); ok {
		t.Fatalf("idempotency key should not exist yet")
	}
	s.SetIdempotency("key-1", map[string]string{"result": "ok"})
	val, ok := s.GetIdempotency("key-1")
	if !ok {
		t.Fatalf("idempotency key should exist after set")
	}
	m, ok := val.(map[string]string)
	if !ok {
		t.Fatalf("idempotency value type wrong")
	}
	if m["result"] != "ok" {
		t.Fatalf("idempotency value = %q, want ok", m["result"])
	}
}
