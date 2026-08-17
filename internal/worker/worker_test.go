package worker

import (
	"sync"
	"testing"
	"time"

	"patrolstation/internal/domain"
	"patrolstation/internal/service"
	"patrolstation/internal/store"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 8, 16, 8, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestService() (*service.Service, *fakeClock, *service.LoggingNotifier) {
	clock := newFakeClock()
	st := store.New("")
	notifier := service.NewLoggingNotifier(nil)
	svc := service.New(st, notifier, clock.Now, 5*time.Minute, 4*time.Hour)
	return svc, clock, notifier
}

func TestWorker_FireIncidentEscalation(t *testing.T) {
	svc, clock, notifier := newTestService()
	wkr := New(svc, time.Hour, time.Hour, nil)

	// Report a fire incident — should trigger immediate SMS
	inc, err := svc.ReportIncident(service.ReportIncidentRequest{
		ShiftID:     "shift-1",
		ReporterID:  "ranger-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeFire,
		Description: "Wildfire detected",
		Location:    "N48.2",
	})
	if err != nil {
		t.Fatalf("ReportIncident: %v", err)
	}

	// Immediate SMS should have been sent
	initialAlerts := notifier.Alerts()
	smsCount := 0
	for _, a := range initialAlerts {
		if a.Type == "sms" {
			smsCount++
		}
	}
	if smsCount != 1 {
		t.Fatalf("expected 1 immediate SMS, got %d", smsCount)
	}

	// Advance past 5-minute SLA without acknowledgement
	clock.Advance(5*time.Minute + time.Second)

	// Run escalation check
	wkr.RunOnce()

	// Incident should be escalated
	inc, _ = svc.GetIncident(inc.ID)
	if inc.Status != domain.IncidentStatusEscalated {
		t.Fatalf("status = %q, want escalated after 5 min", inc.Status)
	}

	// Escalation should trigger additional SMS
	allAlerts := notifier.Alerts()
	totalSMS := 0
	for _, a := range allAlerts {
		if a.Type == "sms" {
			totalSMS++
		}
	}
	if totalSMS < 2 {
		t.Fatalf("expected at least 2 SMS (initial + escalation), got %d", totalSMS)
	}
}

func TestWorker_NormalIncidentAutoEscalation(t *testing.T) {
	svc, clock, _ := newTestService()
	wkr := New(svc, time.Hour, time.Hour, nil)

	// Report a normal incident
	inc, err := svc.ReportIncident(service.ReportIncidentRequest{
		ShiftID:     "shift-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeNormal,
		Description: "Broken fence section",
	})
	if err != nil {
		t.Fatalf("ReportIncident: %v", err)
	}

	// Before deadline — no escalation
	clock.Advance(3 * time.Hour)
	wkr.RunOnce()
	inc, _ = svc.GetIncident(inc.ID)
	if inc.Status != domain.IncidentStatusReported {
		t.Fatalf("status = %q, want reported before deadline", inc.Status)
	}

	// Advance past 4-hour SLA — should auto-escalate
	clock.Advance(1*time.Hour + time.Second)
	wkr.RunOnce()

	inc, _ = svc.GetIncident(inc.ID)
	if inc.Status != domain.IncidentStatusEscalated {
		t.Fatalf("status = %q, want escalated after 4h", inc.Status)
	}
}

func TestWorker_OfflineSyncTimestampOrder(t *testing.T) {
	svc, _, _ := newTestService()
	wkr := New(svc, time.Hour, time.Hour, nil)

	base := time.Date(2026, 8, 16, 9, 0, 0, 0, time.UTC)

	// Report incidents offline with out-of-order timestamps
	inc1, _ := svc.ReportIncident(service.ReportIncidentRequest{
		ShiftID:     "shift-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeNormal,
		Description: "Incident at 9:30",
		ReportedAt:  base.Add(30 * time.Minute),
		Offline:     true,
		ClientID:    "client-1",
	})
	inc2, _ := svc.ReportIncident(service.ReportIncidentRequest{
		ShiftID:     "shift-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeNormal,
		Description: "Incident at 9:00",
		ReportedAt:  base,
		Offline:     true,
		ClientID:    "client-2",
	})
	inc3, _ := svc.ReportIncident(service.ReportIncidentRequest{
		ShiftID:     "shift-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeNormal,
		Description: "Incident at 9:15",
		ReportedAt:  base.Add(15 * time.Minute),
		Offline:     true,
		ClientID:    "client-3",
	})

	if !inc1.Offline || !inc2.Offline || !inc3.Offline {
		t.Fatalf("all incidents should be marked offline")
	}

	// Before sync, incidents should not be in the store
	if len(svc.ListIncidents()) != 0 {
		t.Fatalf("incidents should not be in store before sync, got %d", len(svc.ListIncidents()))
	}

	// Sync offline data
	wkr.RunOnce()

	// After sync, all should be in the store
	incidents := svc.ListIncidents()
	if len(incidents) != 3 {
		t.Fatalf("expected 3 synced incidents, got %d", len(incidents))
	}

	// Verify original timestamps are preserved
	for _, inc := range incidents {
		if inc.ClientID == "client-1" && !inc.ReportedAt.Equal(base.Add(30*time.Minute)) {
			t.Fatalf("client-1 timestamp not preserved")
		}
		if inc.ClientID == "client-2" && !inc.ReportedAt.Equal(base) {
			t.Fatalf("client-2 timestamp not preserved")
		}
		if inc.ClientID == "client-3" && !inc.ReportedAt.Equal(base.Add(15*time.Minute)) {
			t.Fatalf("client-3 timestamp not preserved")
		}
	}
}

func TestWorker_OfflineConflictPreservesOriginalTime(t *testing.T) {
	svc, _, _ := newTestService()
	wkr := New(svc, time.Hour, time.Hour, nil)

	base := time.Date(2026, 8, 16, 9, 0, 0, 0, time.UTC)
	originalReportedAt := base.Add(10 * time.Minute)

	// Report an incident online first
	onlineInc, _ := svc.ReportIncident(service.ReportIncidentRequest{
		ShiftID:     "shift-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeNormal,
		Description: "Online report",
		ReportedAt:  originalReportedAt,
		ClientID:    "client-dup",
	})
	if len(svc.ListIncidents()) != 1 {
		t.Fatalf("expected 1 online incident, got %d", len(svc.ListIncidents()))
	}

	// Report the same incident offline (same ClientID) with a different timestamp
	_, _ = svc.ReportIncident(service.ReportIncidentRequest{
		ShiftID:     "shift-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeNormal,
		Description: "Offline duplicate",
		ReportedAt:  base.Add(2 * time.Hour), // later timestamp
		Offline:     true,
		ClientID:    "client-dup",
	})

	// Sync — should detect duplicate and NOT create a new incident
	wkr.RunOnce()

	incidents := svc.ListIncidents()
	if len(incidents) != 1 {
		t.Fatalf("expected 1 incident after sync (dedup), got %d", len(incidents))
	}

	// The original report time should be preserved
	if !incidents[0].ReportedAt.Equal(originalReportedAt) {
		t.Fatalf("original report time = %v, want %v", incidents[0].ReportedAt, originalReportedAt)
	}
	if incidents[0].ID != onlineInc.ID {
		t.Fatalf("should be the same incident as the online one")
	}
}
