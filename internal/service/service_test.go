package service

import (
	"sync"
	"testing"
	"time"

	"patrolstation/internal/domain"
	"patrolstation/internal/store"
)

// fakeClock provides a controllable clock for testing time-based logic.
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

func newTestService() (*Service, *fakeClock, *LoggingNotifier) {
	clock := newFakeClock()
	st := store.New("")
	notifier := NewLoggingNotifier(nil)
	svc := New(st, notifier, clock.Now, 5*time.Minute, 4*time.Hour)
	return svc, clock, notifier
}

func TestService_TaskDispatchAndShift(t *testing.T) {
	svc, _, _ := newTestService()

	task, err := svc.CreateTask(CreateTaskRequest{
		Title:     "North Ridge Patrol",
		StationID: "station-north",
		CreatedBy: "master-1",
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if task.Status != domain.TaskStatusCreated {
		t.Fatalf("status = %q, want created", task.Status)
	}

	task, err = svc.DispatchTask(task.ID)
	if err != nil {
		t.Fatalf("DispatchTask: %v", err)
	}
	if task.Status != domain.TaskStatusDispatched {
		t.Fatalf("status = %q, want dispatched", task.Status)
	}

	start := time.Date(2026, 8, 16, 8, 0, 0, 0, time.UTC)
	end := start.Add(4 * time.Hour)
	shift, err := svc.AddShift(AddShiftRequest{
		TaskID:    task.ID,
		LeaderID:  "leader-1",
		RangerIDs: []string{"ranger-1", "ranger-2"},
		StartTime: start,
		EndTime:   end,
	})
	if err != nil {
		t.Fatalf("AddShift: %v", err)
	}
	if shift.Status != domain.ShiftStatusPending {
		t.Fatalf("shift status = %q, want pending", shift.Status)
	}

	task, _ = svc.GetTask(task.ID)
	if task.Status != domain.TaskStatusScheduled {
		t.Fatalf("task status = %q, want scheduled", task.Status)
	}

	shift, err = svc.StartShift(shift.ID)
	if err != nil {
		t.Fatalf("StartShift: %v", err)
	}
	if shift.Status != domain.ShiftStatusInProgress {
		t.Fatalf("shift status = %q, want in_progress", shift.Status)
	}

	task, _ = svc.GetTask(task.ID)
	if task.Status != domain.TaskStatusInProgress {
		t.Fatalf("task status = %q, want in_progress", task.Status)
	}

	shift, err = svc.CompleteShift(shift.ID)
	if err != nil {
		t.Fatalf("CompleteShift: %v", err)
	}
	if shift.Status != domain.ShiftStatusCompleted {
		t.Fatalf("shift status = %q, want completed", shift.Status)
	}

	// Error path: cannot dispatch an already-dispatched task again (it's now in_progress)
	if _, err := svc.DispatchTask(task.ID); err == nil {
		t.Fatalf("expected error re-dispatching in_progress task")
	}
}

func TestService_ResourceConflictQueue(t *testing.T) {
	svc, clock, _ := newTestService()

	res, err := svc.RegisterResource(RegisterResourceRequest{
		Type:      domain.ResourceTypeVehicle,
		Name:      "Truck A",
		StationID: "station-north",
	})
	if err != nil {
		t.Fatalf("RegisterResource: %v", err)
	}

	start := clock.Now()
	end := start.Add(2 * time.Hour)

	r1, err := svc.ReserveResource(ReserveRequest{
		ResourceID:  res.ID,
		ShiftID:     "shift-a",
		StartTime:   start,
		EndTime:     end,
		SubmittedAt: start,
	})
	if err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if r1.Waiting {
		t.Fatalf("first reservation should be active, not waiting")
	}

	overlapStart := start.Add(1 * time.Hour)
	overlapEnd := start.Add(3 * time.Hour)
	r2, err := svc.ReserveResource(ReserveRequest{
		ResourceID:  res.ID,
		ShiftID:     "shift-b",
		StartTime:   overlapStart,
		EndTime:     overlapEnd,
		SubmittedAt: start.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("second reserve: %v", err)
	}
	if !r2.Waiting {
		t.Fatalf("second reservation should be waiting due to conflict")
	}
	if r2.Conflict == nil {
		t.Fatalf("second reservation should have conflict info")
	}

	// Release the first reservation; the second should be promoted
	released, promoted, err := svc.ReleaseReservation(r1.Reservation.ID)
	if err != nil {
		t.Fatalf("ReleaseReservation: %v", err)
	}
	if released.Status != domain.ReservationStatusReleased {
		t.Fatalf("released status = %q, want released", released.Status)
	}
	if promoted == nil {
		t.Fatalf("waiting reservation should be promoted after release")
	}
	if promoted.ShiftID != "shift-b" {
		t.Fatalf("promoted shift = %q, want shift-b", promoted.ShiftID)
	}
}

func TestService_IncidentReporting(t *testing.T) {
	svc, clock, notifier := newTestService()

	// Critical incident: fire — must trigger SMS and station master notification
	inc, err := svc.ReportIncident(ReportIncidentRequest{
		ShiftID:     "shift-1",
		ReporterID:  "ranger-1",
		StationID:   "station-north",
		Type:        domain.IncidentTypeFire,
		Description: "Wildfire near ridge 3",
		Location:    "N48.2 E120.5",
	})
	if err != nil {
		t.Fatalf("ReportIncident: %v", err)
	}
	if !inc.IsCritical() {
		t.Fatalf("fire incident should be critical")
	}

	alerts := notifier.Alerts()
	smsCount := 0
	masterNotifyCount := 0
	for _, a := range alerts {
		if a.Type == "sms" {
			smsCount++
		}
		if a.Type == "station_master" {
			masterNotifyCount++
		}
	}
	if smsCount != 1 {
		t.Fatalf("expected 1 SMS alert, got %d", smsCount)
	}
	if masterNotifyCount != 1 {
		t.Fatalf("expected 1 station master notification, got %d", masterNotifyCount)
	}

	// Advance past 5-minute SLA without acknowledgement → should escalate
	clock.Advance(5*time.Minute + time.Second)
	escalated := svc.CheckAndEscalate()
	if len(escalated) != 1 {
		t.Fatalf("expected 1 escalation, got %d", len(escalated))
	}

	inc, _ = svc.GetIncident(inc.ID)
	if inc.Status != domain.IncidentStatusEscalated {
		t.Fatalf("status = %q, want escalated", inc.Status)
	}

	// Normal incident — no immediate SMS
	inc2, err := svc.ReportIncident(ReportIncidentRequest{
		ShiftID:     "shift-2",
		Type:        domain.IncidentTypeNormal,
		StationID:   "station-north",
		Description: "Broken fence",
	})
	if err != nil {
		t.Fatalf("ReportIncident normal: %v", err)
	}
	if inc2.IsCritical() {
		t.Fatalf("normal incident should not be critical")
	}

	// Normal incident acknowledged — should not escalate
	ack, err := svc.AcknowledgeIncident(inc2.ID, "leader-1")
	if err != nil {
		t.Fatalf("AcknowledgeIncident: %v", err)
	}
	if ack.Status != domain.IncidentStatusAcknowledged {
		t.Fatalf("status = %q, want acknowledged", ack.Status)
	}

	// Review within SLA
	reviewed, err := svc.ReviewIncident(inc2.ID, "leader-1", "verified and repaired")
	if err != nil {
		t.Fatalf("ReviewIncident: %v", err)
	}
	if reviewed.Status != domain.IncidentStatusReviewed {
		t.Fatalf("status = %q, want reviewed", reviewed.Status)
	}
}

func TestService_HandoverBlockedByMissingMaterials(t *testing.T) {
	svc, _, _ := newTestService()

	// Register two materials
	mat1, _ := svc.RegisterMaterial(RegisterMaterialRequest{
		Name:      "GPS Unit",
		StationID: "station-north",
		Quantity:  5,
	})
	mat2, _ := svc.RegisterMaterial(RegisterMaterialRequest{
		Name:      "First Aid Kit",
		StationID: "station-north",
		Quantity:  3,
	})

	ho, err := svc.InitiateHandover(InitiateHandoverRequest{
		OutgoingShiftID: "shift-a",
		IncomingShiftID: "shift-b",
		StationID:       "station-north",
		MaterialIDs:     []string{mat1.ID, mat2.ID},
	})
	if err != nil {
		t.Fatalf("InitiateHandover: %v", err)
	}
	if ho.Status != domain.HandoverStatusPending {
		t.Fatalf("status = %q, want pending", ho.Status)
	}

	// Scan badge
	ho, err = svc.ScanBadge(ho.ID, "badge-token-123")
	if err != nil {
		t.Fatalf("ScanBadge: %v", err)
	}
	if !ho.BadgeScanned {
		t.Fatalf("badge should be scanned")
	}

	// Verify only one material — leaving one unverified
	ho, err = svc.VerifyMaterial(ho.ID, mat1.ID, true)
	if err != nil {
		t.Fatalf("VerifyMaterial: %v", err)
	}

	// Attempt to complete — should be blocked
	ho, err = svc.CompleteHandover(ho.ID)
	if err == nil {
		t.Fatalf("expected error for missing materials")
	}
	if len(ho.MissingItems) == 0 {
		t.Fatalf("should report missing items")
	}
	if ho.Status != domain.HandoverStatusBlocked {
		t.Fatalf("status = %q, want blocked", ho.Status)
	}

	// Now verify the remaining material and complete
	ho, err = svc.VerifyMaterial(ho.ID, mat2.ID, true)
	if err != nil {
		t.Fatalf("VerifyMaterial mat2: %v", err)
	}
	if ho.Status != domain.HandoverStatusVerified {
		t.Fatalf("status = %q, want verified", ho.Status)
	}

	ho, err = svc.CompleteHandover(ho.ID)
	if err != nil {
		t.Fatalf("CompleteHandover after full verification: %v", err)
	}
	if ho.Status != domain.HandoverStatusCompleted {
		t.Fatalf("status = %q, want completed", ho.Status)
	}
}

func TestService_CrossStationTransferRequiresCoSign(t *testing.T) {
	svc, _, _ := newTestService()

	res, _ := svc.RegisterResource(RegisterResourceRequest{
		Type:      domain.ResourceTypeDrone,
		Name:      "Drone X1",
		StationID: "station-north",
	})

	tf, err := svc.RequestTransfer(RequestTransferRequest{
		FromStationID: "station-north",
		ToStationID:   "station-south",
		ResourceType:  domain.ResourceTypeDrone,
		ResourceID:    res.ID,
		RequestedBy:   "master-north",
	})
	if err != nil {
		t.Fatalf("RequestTransfer: %v", err)
	}
	if tf.Status != domain.TransferStatusRequested {
		t.Fatalf("status = %q, want requested", tf.Status)
	}

	// One master signs — not active yet
	tf, err = svc.SignTransfer(tf.ID, "master-north", true)
	if err != nil {
		t.Fatalf("SignTransfer from: %v", err)
	}
	if tf.Status != domain.TransferStatusSignedOne {
		t.Fatalf("status = %q, want signed_one", tf.Status)
	}

	// Second master signs — becomes active
	tf, err = svc.SignTransfer(tf.ID, "master-south", false)
	if err != nil {
		t.Fatalf("SignTransfer to: %v", err)
	}
	if tf.Status != domain.TransferStatusActive {
		t.Fatalf("status = %q, want active", tf.Status)
	}
	if tf.FromMasterSign == nil || tf.ToMasterSign == nil {
		t.Fatalf("both signatures should be present")
	}

	// Error path: same station
	if _, err := svc.RequestTransfer(RequestTransferRequest{
		FromStationID: "station-a",
		ToStationID:   "station-a",
		ResourceType:  domain.ResourceTypeDrone,
		ResourceID:    res.ID,
	}); err == nil {
		t.Fatalf("expected error for same-station transfer")
	}
}

func TestService_OfflineSyncReturnsChronologicalOrder(t *testing.T) {
	svc, _, _ := newTestService()
	base := time.Date(2026, 8, 16, 9, 0, 0, 0, time.UTC)
	for _, item := range []struct {
		clientID string
		at       time.Time
	}{
		{clientID: "late", at: base.Add(30 * time.Minute)},
		{clientID: "early", at: base},
		{clientID: "middle", at: base.Add(15 * time.Minute)},
	} {
		_, err := svc.ReportIncident(ReportIncidentRequest{
			ClientID: item.clientID, ShiftID: "shift-1", StationID: "station-north",
			Type: domain.IncidentTypeNormal, Description: item.clientID, ReportedAt: item.at, Offline: true,
		})
		if err != nil {
			t.Fatalf("queue %s: %v", item.clientID, err)
		}
	}
	synced, err := svc.SyncOffline()
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want := []string{"early", "middle", "late"}
	for i, clientID := range want {
		if synced[i].ClientID != clientID {
			t.Fatalf("synced[%d] = %q, want %q", i, synced[i].ClientID, clientID)
		}
	}
}
