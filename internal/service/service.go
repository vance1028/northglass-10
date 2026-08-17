package service

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"patrolstation/internal/domain"
	"patrolstation/internal/store"
)

// Notifier abstracts alert delivery so tests can capture and verify notifications.
type Notifier interface {
	SendSMS(to string, message string) error
	NotifyStationMaster(stationID string, incident *domain.Incident) error
	Alerts() []Alert
}

// Alert records a single notification for audit and testing.
type Alert struct {
	Type       string
	StationID  string
	To         string
	Message    string
	IncidentID string
	At         time.Time
}

// LoggingNotifier implements Notifier by recording alerts in memory and logging them.
type LoggingNotifier struct {
	mu     sync.Mutex
	alerts []Alert
	logger *slog.Logger
}

// NewLoggingNotifier creates a LoggingNotifier with an optional logger.
func NewLoggingNotifier(logger *slog.Logger) *LoggingNotifier {
	if logger == nil {
		logger = slog.Default()
	}
	return &LoggingNotifier{logger: logger}
}

func (n *LoggingNotifier) SendSMS(to string, message string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.alerts = append(n.alerts, Alert{Type: "sms", To: to, Message: message, At: time.Now()})
	n.logger.Info("sms alert sent", "to", to, "message", message)
	return nil
}

func (n *LoggingNotifier) NotifyStationMaster(stationID string, incident *domain.Incident) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.alerts = append(n.alerts, Alert{Type: "station_master", StationID: stationID, IncidentID: incident.ID, Message: incident.Description, At: time.Now()})
	n.logger.Info("station master notified", "station", stationID, "incident", incident.ID, "type", incident.Type)
	return nil
}

func (n *LoggingNotifier) Alerts() []Alert {
	n.mu.Lock()
	defer n.mu.Unlock()
	cp := make([]Alert, len(n.alerts))
	copy(cp, n.alerts)
	return cp
}

// Service orchestrates all patrol station business operations.
type Service struct {
	store     *store.Store
	notifier  Notifier
	clock     func() time.Time
	fireSLA   time.Duration
	normalSLA time.Duration

	idMu  sync.Mutex
	idSeq int64

	offlineMu    sync.Mutex
	offlineQueue []*domain.Incident
}

// New creates a Service wired to the given store, notifier, and clock.
func New(s *store.Store, notifier Notifier, clock func() time.Time, fireSLA, normalSLA time.Duration) *Service {
	if clock == nil {
		clock = time.Now
	}
	if notifier == nil {
		notifier = NewLoggingNotifier(nil)
	}
	if fireSLA == 0 {
		fireSLA = 5 * time.Minute
	}
	if normalSLA == 0 {
		normalSLA = 4 * time.Hour
	}
	return &Service{
		store:     s,
		notifier:  notifier,
		clock:     clock,
		fireSLA:   fireSLA,
		normalSLA: normalSLA,
	}
}

func (s *Service) nextID(prefix string) string {
	s.idMu.Lock()
	defer s.idMu.Unlock()
	s.idSeq++
	return fmt.Sprintf("%s-%d", prefix, s.idSeq)
}

// Now returns the current time according to the service clock.
func (s *Service) Now() time.Time {
	return s.clock()
}

// Notifier exposes the notifier for caller inspection (e.g. tests).
func (s *Service) Notifier() Notifier {
	return s.notifier
}

func formatAlert(inc *domain.Incident) string {
	return fmt.Sprintf("[%s] %s incident at %s: %s", inc.ID, inc.Type, inc.Location, inc.Description)
}

// ---------- Task & Shift ----------

// CreateTaskRequest is the input for creating a patrol task.
type CreateTaskRequest struct {
	Title       string
	Description string
	StationID   string
	CreatedBy   string
}

// CreateTask creates a new patrol task in the created state.
func (s *Service) CreateTask(req CreateTaskRequest) (*domain.PatrolTask, error) {
	if req.Title == "" {
		return nil, errors.New("title is required")
	}
	if req.StationID == "" {
		return nil, errors.New("station_id is required")
	}
	now := s.Now()
	task := &domain.PatrolTask{
		ID:          s.nextID("task"),
		Title:       req.Title,
		Description: req.Description,
		StationID:   req.StationID,
		CreatedBy:   req.CreatedBy,
		Status:      domain.TaskStatusCreated,
		ShiftIDs:    []string{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.SaveTask(task); err != nil {
		return nil, err
	}
	return task, nil
}

// DispatchTask moves a task from created to dispatched.
func (s *Service) DispatchTask(taskID string) (*domain.PatrolTask, error) {
	var result *domain.PatrolTask
	err := s.store.UpdateTask(taskID, func(t *domain.PatrolTask) error {
		if err := t.Transition(domain.TaskStatusDispatched, s.Now()); err != nil {
			return err
		}
		cp := *t
		result = &cp
		return nil
	})
	return result, err
}

// AddShiftRequest is the input for creating a shift under a task.
type AddShiftRequest struct {
	TaskID    string
	LeaderID  string
	RangerIDs []string
	StartTime time.Time
	EndTime   time.Time
}

// AddShift creates a shift under a dispatched task and links it.
func (s *Service) AddShift(req AddShiftRequest) (*domain.Shift, error) {
	if req.TaskID == "" {
		return nil, errors.New("task_id is required")
	}
	if req.LeaderID == "" {
		return nil, errors.New("leader_id is required")
	}
	if !req.EndTime.After(req.StartTime) {
		return nil, errors.New("end_time must be after start_time")
	}

	task, err := s.store.GetTask(req.TaskID)
	if err != nil {
		return nil, err
	}
	if task.Status != domain.TaskStatusDispatched && task.Status != domain.TaskStatusScheduled {
		return nil, fmt.Errorf("task must be dispatched or scheduled to add shifts, current: %s", task.Status)
	}

	shift := &domain.Shift{
		ID:        s.nextID("shift"),
		TaskID:    req.TaskID,
		LeaderID:  req.LeaderID,
		RangerIDs: req.RangerIDs,
		StartTime: req.StartTime,
		EndTime:   req.EndTime,
		Status:    domain.ShiftStatusPending,
		CreatedAt: s.Now(),
	}
	if err := s.store.SaveShift(shift); err != nil {
		return nil, err
	}

	err = s.store.UpdateTask(req.TaskID, func(t *domain.PatrolTask) error {
		if t.Status == domain.TaskStatusDispatched {
			return t.Transition(domain.TaskStatusScheduled, s.Now())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.store.UpdateTask(req.TaskID, func(t *domain.PatrolTask) error {
		t.ShiftIDs = append(t.ShiftIDs, shift.ID)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return shift, nil
}

// StartShift moves a shift from assigned to in_progress.
func (s *Service) StartShift(shiftID string) (*domain.Shift, error) {
	var result *domain.Shift
	err := s.store.UpdateShift(shiftID, func(sh *domain.Shift) error {
		if err := sh.Transition(domain.ShiftStatusInProgress); err != nil {
			return err
		}
		cp := *sh
		result = &cp
		return nil
	})
	if err != nil {
		return nil, err
	}
	_ = s.store.UpdateTask(result.TaskID, func(t *domain.PatrolTask) error {
		if t.Status == domain.TaskStatusScheduled {
			return t.Transition(domain.TaskStatusInProgress, s.Now())
		}
		return nil
	})
	return result, nil
}

// CompleteShift moves a shift from in_progress to completed.
func (s *Service) CompleteShift(shiftID string) (*domain.Shift, error) {
	var result *domain.Shift
	err := s.store.UpdateShift(shiftID, func(sh *domain.Shift) error {
		if err := sh.Transition(domain.ShiftStatusCompleted); err != nil {
			return err
		}
		cp := *sh
		result = &cp
		return nil
	})
	return result, err
}

// GetTask returns a task by ID.
func (s *Service) GetTask(id string) (*domain.PatrolTask, error) {
	return s.store.GetTask(id)
}

// GetShift returns a shift by ID.
func (s *Service) GetShift(id string) (*domain.Shift, error) {
	return s.store.GetShift(id)
}

// ---------- Resource ----------

// RegisterResourceRequest creates a new vehicle or drone.
type RegisterResourceRequest struct {
	Type      domain.ResourceType
	Name      string
	StationID string
}

// RegisterResource registers a new vehicle or drone.
func (s *Service) RegisterResource(req RegisterResourceRequest) (*domain.Resource, error) {
	if req.Name == "" {
		return nil, errors.New("name is required")
	}
	if req.Type != domain.ResourceTypeVehicle && req.Type != domain.ResourceTypeDrone {
		return nil, errors.New("invalid resource type")
	}
	r := &domain.Resource{
		ID:        s.nextID("res"),
		Type:      req.Type,
		Name:      req.Name,
		StationID: req.StationID,
	}
	if err := s.store.SaveResource(r); err != nil {
		return nil, err
	}
	return r, nil
}

// ReserveRequest is the input for reserving a resource.
type ReserveRequest struct {
	ResourceID     string
	ShiftID        string
	StartTime      time.Time
	EndTime        time.Time
	SubmittedAt    time.Time
	IdempotencyKey string
}

// ReserveResult contains the reservation outcome and conflict details if any.
type ReserveResult struct {
	Reservation domain.Reservation
	Conflict    *domain.Reservation
	Waiting     bool
}

// ReserveResource attempts to reserve a resource for a time window.
// On conflict the reservation enters the waiting queue, ordered by submission timestamp.
func (s *Service) ReserveResource(req ReserveRequest) (*ReserveResult, error) {
	if req.ResourceID == "" {
		return nil, errors.New("resource_id is required")
	}
	if req.ShiftID == "" {
		return nil, errors.New("shift_id is required")
	}
	if !req.EndTime.After(req.StartTime) {
		return nil, errors.New("end_time must be after start_time")
	}
	if req.IdempotencyKey != "" {
		if cached, ok := s.store.GetIdempotency(req.IdempotencyKey); ok {
			if rr, ok := cached.(*ReserveResult); ok {
				return rr, nil
			}
		}
	}

	submitted := req.SubmittedAt
	if submitted.IsZero() {
		submitted = s.Now()
	}

	reservation := domain.Reservation{
		ID:          s.nextID("rsv"),
		ResourceID:  req.ResourceID,
		ShiftID:     req.ShiftID,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
		SubmittedAt: submitted,
	}

	created, conflict, err := s.store.TryReserveResource(reservation)
	if err != nil {
		return nil, err
	}

	result := &ReserveResult{
		Reservation: created,
		Conflict:    conflict,
		Waiting:     created.Status == domain.ReservationStatusWaiting,
	}
	if req.IdempotencyKey != "" {
		s.store.SetIdempotency(req.IdempotencyKey, result)
	}
	return result, nil
}

// ReleaseReservation releases an active reservation and promotes the next waiting one.
func (s *Service) ReleaseReservation(reservationID string) (*domain.Reservation, *domain.Reservation, error) {
	released, promoted, err := s.store.ReleaseReservation(reservationID)
	if err != nil {
		return nil, nil, err
	}
	return &released, promoted, nil
}

// GetResource returns a resource by ID.
func (s *Service) GetResource(id string) (*domain.Resource, error) {
	return s.store.GetResource(id)
}

// ---------- Incident ----------

// ReportIncidentRequest is the input for reporting an incident.
type ReportIncidentRequest struct {
	ClientID       string
	ShiftID        string
	ReporterID     string
	StationID      string
	Type           domain.IncidentType
	Description    string
	Location       string
	ReportedAt     time.Time
	Offline        bool
	IdempotencyKey string
}

// ReportIncident creates an incident report, either online or offline.
// Critical incidents (fire/poaching) trigger immediate station master notification and SMS.
func (s *Service) ReportIncident(req ReportIncidentRequest) (*domain.Incident, error) {
	if req.ShiftID == "" {
		return nil, errors.New("shift_id is required")
	}
	if req.Type == "" {
		return nil, errors.New("type is required")
	}

	reportedAt := req.ReportedAt
	if reportedAt.IsZero() {
		reportedAt = s.Now()
	}

	severity := domain.IncidentSeverityNormal
	if req.Type == domain.IncidentTypeFire || req.Type == domain.IncidentTypePoaching {
		severity = domain.IncidentSeverityCritical
	}

	now := s.Now()
	incident := &domain.Incident{
		ID:          s.nextID("inc"),
		ClientID:    req.ClientID,
		ShiftID:     req.ShiftID,
		ReporterID:  req.ReporterID,
		StationID:   req.StationID,
		Type:        req.Type,
		Severity:    severity,
		Description: req.Description,
		Location:    req.Location,
		ReportedAt:  reportedAt,
		ReceivedAt:  now,
		Status:      domain.IncidentStatusReported,
		Offline:     req.Offline,
	}
	incident.SetDeadline(now, s.fireSLA, s.normalSLA)

	if req.Offline {
		s.offlineMu.Lock()
		s.offlineQueue = append(s.offlineQueue, incident)
		s.offlineMu.Unlock()
		return incident, nil
	}

	if req.IdempotencyKey != "" {
		if cached, ok := s.store.GetIdempotency(req.IdempotencyKey); ok {
			if inc, ok := cached.(*domain.Incident); ok {
				return inc, nil
			}
		}
	}

	if err := s.store.SaveIncident(incident); err != nil {
		return nil, err
	}

	if incident.IsCritical() {
		_ = s.notifier.NotifyStationMaster(incident.StationID, incident)
		_ = s.notifier.SendSMS("station_master:"+incident.StationID, formatAlert(incident))
	}

	if req.IdempotencyKey != "" {
		s.store.SetIdempotency(req.IdempotencyKey, incident)
	}

	return incident, nil
}

// AcknowledgeIncident marks an incident as acknowledged by a reviewer.
func (s *Service) AcknowledgeIncident(incidentID, reviewerID string) (*domain.Incident, error) {
	var result *domain.Incident
	err := s.store.UpdateIncident(incidentID, func(inc *domain.Incident) error {
		if err := inc.Acknowledge(reviewerID); err != nil {
			return err
		}
		cp := *inc
		result = &cp
		return nil
	})
	return result, err
}

// ReviewIncident marks an incident as reviewed with a result.
func (s *Service) ReviewIncident(incidentID, reviewerID, reviewResult string) (*domain.Incident, error) {
	var result *domain.Incident
	err := s.store.UpdateIncident(incidentID, func(inc *domain.Incident) error {
		if err := inc.Review(reviewerID, reviewResult, s.Now()); err != nil {
			return err
		}
		cp := *inc
		result = &cp
		return nil
	})
	return result, err
}

// GetIncident returns an incident by ID.
func (s *Service) GetIncident(id string) (*domain.Incident, error) {
	return s.store.GetIncident(id)
}

// ListIncidents returns all incidents.
func (s *Service) ListIncidents() []*domain.Incident {
	return s.store.ListIncidents()
}

// SyncOffline processes the offline incident queue, uploading events sorted by original report time.
// Duplicate client IDs are idempotent; the original report timestamp is always preserved.
func (s *Service) SyncOffline() ([]*domain.Incident, error) {
	s.offlineMu.Lock()
	queue := s.offlineQueue
	s.offlineQueue = nil
	s.offlineMu.Unlock()

	if len(queue) == 0 {
		return nil, nil
	}

	sort.SliceStable(queue, func(i, j int) bool {
		return queue[i].ReportedAt.Before(queue[j].ReportedAt)
	})

	var synced []*domain.Incident
	for _, inc := range queue {
		if inc.ClientID != "" {
			if existing, ok := s.store.GetIncidentByClientID(inc.ClientID); ok {
				synced = append(synced, existing)
				continue
			}
		}
		inc.ReceivedAt = s.Now()
		if err := s.store.SaveIncident(inc); err != nil {
			s.offlineMu.Lock()
			s.offlineQueue = append(s.offlineQueue, inc)
			s.offlineMu.Unlock()
			continue
		}
		synced = append(synced, inc)

		if inc.IsCritical() {
			_ = s.notifier.NotifyStationMaster(inc.StationID, inc)
			_ = s.notifier.SendSMS("station_master:"+inc.StationID, formatAlert(inc))
		}
	}
	return synced, nil
}

// CheckAndEscalate scans all incidents and escalates those past their deadline.
// Returns the IDs of incidents that were escalated in this pass.
func (s *Service) CheckAndEscalate() []string {
	now := s.Now()
	var escalated []string
	for _, inc := range s.ListIncidents() {
		if !inc.IsOverdue(now) {
			continue
		}
		_ = s.store.UpdateIncident(inc.ID, func(stored *domain.Incident) error {
			stored.Escalate(now)
			return nil
		})
		_ = s.notifier.NotifyStationMaster(inc.StationID, inc)
		if inc.IsCritical() {
			_ = s.notifier.SendSMS("station_master:"+inc.StationID, "ESCALATION: "+formatAlert(inc))
		}
		escalated = append(escalated, inc.ID)
	}
	return escalated
}

// ---------- Material ----------

// RegisterMaterialRequest creates a new material stock item.
type RegisterMaterialRequest struct {
	Name      string
	SKU       string
	StationID string
	Quantity  int
}

// RegisterMaterial registers a new material item.
func (s *Service) RegisterMaterial(req RegisterMaterialRequest) (*domain.Material, error) {
	if req.Name == "" {
		return nil, errors.New("name is required")
	}
	if req.Quantity < 0 {
		return nil, errors.New("quantity must be non-negative")
	}
	m := &domain.Material{
		ID:        s.nextID("mat"),
		Name:      req.Name,
		SKU:       req.SKU,
		StationID: req.StationID,
		Quantity:  req.Quantity,
	}
	if err := s.store.SaveMaterial(m); err != nil {
		return nil, err
	}
	return m, nil
}

// RequisitionMaterial deducts quantity from a material for a shift.
func (s *Service) RequisitionMaterial(materialID, shiftID string, quantity int) (*domain.Material, error) {
	if quantity <= 0 {
		return nil, errors.New("quantity must be positive")
	}
	var result *domain.Material
	err := s.store.UpdateMaterial(materialID, func(m *domain.Material) error {
		txn := domain.MaterialTransaction{
			ID:         s.nextID("txn"),
			MaterialID: materialID,
			ShiftID:    shiftID,
			Type:       domain.MaterialTxnRequisition,
			Quantity:   quantity,
			Timestamp:  s.Now(),
		}
		if err := m.Requisition(txn); err != nil {
			return err
		}
		cp := *m
		result = &cp
		return nil
	})
	return result, err
}

// ReturnMaterial adds quantity back to a material from a shift.
func (s *Service) ReturnMaterial(materialID, shiftID string, quantity int) (*domain.Material, error) {
	if quantity <= 0 {
		return nil, errors.New("quantity must be positive")
	}
	var result *domain.Material
	err := s.store.UpdateMaterial(materialID, func(m *domain.Material) error {
		txn := domain.MaterialTransaction{
			ID:         s.nextID("txn"),
			MaterialID: materialID,
			ShiftID:    shiftID,
			Type:       domain.MaterialTxnReturn,
			Quantity:   quantity,
			Timestamp:  s.Now(),
		}
		if err := m.Return(txn); err != nil {
			return err
		}
		cp := *m
		result = &cp
		return nil
	})
	return result, err
}

// GetMaterial returns a material by ID.
func (s *Service) GetMaterial(id string) (*domain.Material, error) {
	return s.store.GetMaterial(id)
}

// ---------- Handover ----------

// InitiateHandoverRequest starts a shift handover with a material checklist.
type InitiateHandoverRequest struct {
	OutgoingShiftID string
	IncomingShiftID string
	StationID       string
	MaterialIDs     []string
}

// InitiateHandover creates a handover record in the pending state.
func (s *Service) InitiateHandover(req InitiateHandoverRequest) (*domain.Handover, error) {
	if req.OutgoingShiftID == "" || req.IncomingShiftID == "" {
		return nil, errors.New("both shift IDs are required")
	}
	checklist := make(map[string]bool, len(req.MaterialIDs))
	for _, id := range req.MaterialIDs {
		checklist[id] = false
	}
	h := &domain.Handover{
		ID:                s.nextID("ho"),
		OutgoingShiftID:   req.OutgoingShiftID,
		IncomingShiftID:   req.IncomingShiftID,
		StationID:         req.StationID,
		MaterialChecklist: checklist,
		Status:            domain.HandoverStatusPending,
		CreatedAt:         s.Now(),
	}
	if err := s.store.SaveHandover(h); err != nil {
		return nil, err
	}
	return h, nil
}

// ScanBadge records the badge token and moves the handover to badge_scanned.
func (s *Service) ScanBadge(handoverID, badgeToken string) (*domain.Handover, error) {
	if badgeToken == "" {
		return nil, errors.New("badge_token is required")
	}
	var result *domain.Handover
	err := s.store.UpdateHandover(handoverID, func(h *domain.Handover) error {
		if err := h.Transition(domain.HandoverStatusBadgeScanned); err != nil {
			return err
		}
		h.BadgeScanned = true
		h.BadgeToken = badgeToken
		cp := *h
		result = &cp
		return nil
	})
	return result, err
}

// VerifyMaterial marks a material in the handover checklist as verified.
func (s *Service) VerifyMaterial(handoverID, materialID string, verified bool) (*domain.Handover, error) {
	var result *domain.Handover
	err := s.store.UpdateHandover(handoverID, func(h *domain.Handover) error {
		if err := h.VerifyMaterial(materialID, verified); err != nil {
			return err
		}
		allVerified := true
		for _, v := range h.MaterialChecklist {
			if !v {
				allVerified = false
				break
			}
		}
		if allVerified {
			if h.Status == domain.HandoverStatusBadgeScanned || h.Status == domain.HandoverStatusBlocked {
				_ = h.Transition(domain.HandoverStatusVerified)
			}
		} else if h.Status == domain.HandoverStatusBlocked {
			_ = h.Transition(domain.HandoverStatusBadgeScanned)
		}
		cp := *h
		result = &cp
		return nil
	})
	return result, err
}

// CompleteHandover finalises the handover if badge scanned and all materials verified.
func (s *Service) CompleteHandover(handoverID string) (*domain.Handover, error) {
	var result *domain.Handover
	err := s.store.UpdateHandover(handoverID, func(h *domain.Handover) error {
		if err := h.CanComplete(); err != nil {
			if errors.Is(err, domain.ErrMissingMaterials) {
				_ = h.Transition(domain.HandoverStatusBlocked)
			}
			return err
		}
		if err := h.Transition(domain.HandoverStatusCompleted); err != nil {
			return err
		}
		now := s.Now()
		h.CompletedAt = &now
		cp := *h
		result = &cp
		return nil
	})
	if err != nil {
		_ = s.store.UpdateHandover(handoverID, func(h *domain.Handover) error {
			cp := *h
			result = &cp
			return nil
		})
	}
	return result, err
}

// GetHandover returns a handover by ID.
func (s *Service) GetHandover(id string) (*domain.Handover, error) {
	return s.store.GetHandover(id)
}

// ---------- Transfer ----------

// RequestTransferRequest starts a cross-station resource transfer.
type RequestTransferRequest struct {
	FromStationID string
	ToStationID   string
	ResourceType  domain.ResourceType
	ResourceID    string
	RequestedBy   string
}

// RequestTransfer creates a transfer in the requested state.
func (s *Service) RequestTransfer(req RequestTransferRequest) (*domain.Transfer, error) {
	if req.FromStationID == "" || req.ToStationID == "" {
		return nil, errors.New("both station IDs are required")
	}
	if req.FromStationID == req.ToStationID {
		return nil, errors.New("from and to stations must differ")
	}
	t := &domain.Transfer{
		ID:            s.nextID("xfr"),
		FromStationID: req.FromStationID,
		ToStationID:   req.ToStationID,
		ResourceType:  req.ResourceType,
		ResourceID:    req.ResourceID,
		RequestedBy:   req.RequestedBy,
		Status:        domain.TransferStatusRequested,
		CreatedAt:     s.Now(),
	}
	if err := s.store.SaveTransfer(t); err != nil {
		return nil, err
	}
	return t, nil
}

// SignTransfer records a station master's signature. Transfer becomes active only when both sign.
func (s *Service) SignTransfer(transferID, masterID string, isFromMaster bool) (*domain.Transfer, error) {
	var result *domain.Transfer
	err := s.store.UpdateTransfer(transferID, func(t *domain.Transfer) error {
		if err := t.Sign(masterID, isFromMaster, s.Now()); err != nil {
			return err
		}
		cp := *t
		result = &cp
		return nil
	})
	return result, err
}

// RejectTransfer marks a transfer as rejected.
func (s *Service) RejectTransfer(transferID, masterID string) (*domain.Transfer, error) {
	var result *domain.Transfer
	err := s.store.UpdateTransfer(transferID, func(t *domain.Transfer) error {
		if err := t.Reject(masterID, s.Now()); err != nil {
			return err
		}
		cp := *t
		result = &cp
		return nil
	})
	return result, err
}

// GetTransfer returns a transfer by ID.
func (s *Service) GetTransfer(id string) (*domain.Transfer, error) {
	return s.store.GetTransfer(id)
}

// Persist delegates to the underlying store.
func (s *Service) Persist() error {
	return s.store.Persist()
}
