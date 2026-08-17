package store

import (
	"encoding/json"
	"errors"
	"os"
	"sync"

	"patrolstation/internal/domain"
)

var (
	ErrNotFound = errors.New("not found")
)

// snapshot is the on-disk representation of the entire store state.
type snapshot struct {
	Tasks     []*domain.PatrolTask `json:"tasks"`
	Shifts    []*domain.Shift      `json:"shifts"`
	Resources []*domain.Resource   `json:"resources"`
	Incidents []*domain.Incident   `json:"incidents"`
	Materials []*domain.Material   `json:"materials"`
	Handovers []*domain.Handover   `json:"handovers"`
	Transfers []*domain.Transfer   `json:"transfers"`
}

// Store is a thread-safe in-memory store with optional JSON file persistence.
type Store struct {
	mu          sync.RWMutex
	tasks       map[string]*domain.PatrolTask
	shifts      map[string]*domain.Shift
	resources   map[string]*domain.Resource
	incidents   map[string]*domain.Incident
	materials   map[string]*domain.Material
	handovers   map[string]*domain.Handover
	transfers   map[string]*domain.Transfer
	idempotency map[string]any
	dataFile    string
}

// New creates a Store. If dataFile is non-empty it loads existing data on startup.
func New(dataFile string) *Store {
	s := &Store{
		tasks:       make(map[string]*domain.PatrolTask),
		shifts:      make(map[string]*domain.Shift),
		resources:   make(map[string]*domain.Resource),
		incidents:   make(map[string]*domain.Incident),
		materials:   make(map[string]*domain.Material),
		handovers:   make(map[string]*domain.Handover),
		transfers:   make(map[string]*domain.Transfer),
		idempotency: make(map[string]any),
		dataFile:    dataFile,
	}
	if dataFile != "" {
		_ = s.Load()
	}
	return s
}

// ---------- Task ----------

func (s *Store) SaveTask(task *domain.PatrolTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks[task.ID] = task
	return nil
}

func (s *Store) GetTask(id string) (*domain.PatrolTask, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tasks[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *t
	return &cp, nil
}

func (s *Store) UpdateTask(id string, fn func(*domain.PatrolTask) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return ErrNotFound
	}
	return fn(t)
}

func (s *Store) ListTasks() []*domain.PatrolTask {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*domain.PatrolTask, 0, len(s.tasks))
	for _, t := range s.tasks {
		cp := *t
		result = append(result, &cp)
	}
	return result
}

// ---------- Shift ----------

func (s *Store) SaveShift(shift *domain.Shift) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shifts[shift.ID] = shift
	return nil
}

func (s *Store) GetShift(id string) (*domain.Shift, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sh, ok := s.shifts[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *sh
	return &cp, nil
}

func (s *Store) UpdateShift(id string, fn func(*domain.Shift) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, ok := s.shifts[id]
	if !ok {
		return ErrNotFound
	}
	return fn(sh)
}

// ---------- Resource ----------

func (s *Store) SaveResource(r *domain.Resource) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resources[r.ID] = r
	return nil
}

func (s *Store) GetResource(id string) (*domain.Resource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.resources[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *r
	cp.Reservations = append([]domain.Reservation(nil), r.Reservations...)
	return &cp, nil
}

func (s *Store) UpdateResource(id string, fn func(*domain.Resource) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.resources[id]
	if !ok {
		return ErrNotFound
	}
	return fn(r)
}

// TryReserveResource atomically checks for conflicts and creates a reservation.
// If the time window overlaps an active reservation, the new one enters the waiting queue.
// Returns the created reservation, the conflicting reservation (if any), and an error.
func (s *Store) TryReserveResource(res domain.Reservation) (created domain.Reservation, conflict *domain.Reservation, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, ok := s.resources[res.ResourceID]
	if !ok {
		return domain.Reservation{}, nil, ErrNotFound
	}

	if existing, found := r.HasActiveOverlap(res.StartTime, res.EndTime); found {
		res.Status = domain.ReservationStatusWaiting
		r.AddReservation(res)
		ex := existing
		return res, &ex, nil
	}

	res.Status = domain.ReservationStatusActive
	r.AddReservation(res)
	return res, nil, nil
}

// ReleaseReservation marks a reservation as released and promotes the next waiting one.
func (s *Store) ReleaseReservation(reservationID string) (released domain.Reservation, promoted *domain.Reservation, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, r := range s.resources {
		if rel, prom, found := r.ReleaseReservation(reservationID); found {
			return rel, prom, nil
		}
	}
	return domain.Reservation{}, nil, ErrNotFound
}

// ---------- Incident ----------

func (s *Store) SaveIncident(inc *domain.Incident) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.incidents[inc.ID] = inc
	return nil
}

func (s *Store) GetIncident(id string) (*domain.Incident, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	inc, ok := s.incidents[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *inc
	return &cp, nil
}

func (s *Store) GetIncidentByClientID(clientID string) (*domain.Incident, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, inc := range s.incidents {
		if inc.ClientID == clientID && clientID != "" {
			cp := *inc
			return &cp, true
		}
	}
	return nil, false
}

func (s *Store) UpdateIncident(id string, fn func(*domain.Incident) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	inc, ok := s.incidents[id]
	if !ok {
		return ErrNotFound
	}
	return fn(inc)
}

func (s *Store) ListIncidents() []*domain.Incident {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]*domain.Incident, 0, len(s.incidents))
	for _, inc := range s.incidents {
		cp := *inc
		result = append(result, &cp)
	}
	return result
}

// ---------- Material ----------

func (s *Store) SaveMaterial(m *domain.Material) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.materials[m.ID] = m
	return nil
}

func (s *Store) GetMaterial(id string) (*domain.Material, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.materials[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *m
	return &cp, nil
}

func (s *Store) UpdateMaterial(id string, fn func(*domain.Material) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.materials[id]
	if !ok {
		return ErrNotFound
	}
	return fn(m)
}

// ---------- Handover ----------

func (s *Store) SaveHandover(h *domain.Handover) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handovers[h.ID] = h
	return nil
}

func (s *Store) GetHandover(id string) (*domain.Handover, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	h, ok := s.handovers[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *h
	return &cp, nil
}

func (s *Store) UpdateHandover(id string, fn func(*domain.Handover) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.handovers[id]
	if !ok {
		return ErrNotFound
	}
	return fn(h)
}

// ---------- Transfer ----------

func (s *Store) SaveTransfer(t *domain.Transfer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.transfers[t.ID] = t
	return nil
}

func (s *Store) GetTransfer(id string) (*domain.Transfer, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.transfers[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *t
	return &cp, nil
}

func (s *Store) UpdateTransfer(id string, fn func(*domain.Transfer) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.transfers[id]
	if !ok {
		return ErrNotFound
	}
	return fn(t)
}

// ---------- Idempotency ----------

func (s *Store) GetIdempotency(key string) (any, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.idempotency[key]
	return v, ok
}

func (s *Store) SetIdempotency(key string, value any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idempotency[key] = value
}

// ---------- Persistence ----------

// Persist writes the entire store state to the JSON data file.
func (s *Store) Persist() error {
	if s.dataFile == "" {
		return nil
	}
	s.mu.RLock()
	snap := snapshot{
		Tasks:     collect(s.tasks),
		Shifts:    collect(s.shifts),
		Resources: collect(s.resources),
		Incidents: collect(s.incidents),
		Materials: collect(s.materials),
		Handovers: collect(s.handovers),
		Transfers: collect(s.transfers),
	}
	s.mu.RUnlock()

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.dataFile + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, s.dataFile)
}

// Load restores the store state from the JSON data file.
func (s *Store) Load() error {
	data, err := os.ReadFile(s.dataFile)
	if err != nil {
		return err
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tasks = make(map[string]*domain.PatrolTask, len(snap.Tasks))
	for _, t := range snap.Tasks {
		s.tasks[t.ID] = t
	}
	s.shifts = make(map[string]*domain.Shift, len(snap.Shifts))
	for _, sh := range snap.Shifts {
		s.shifts[sh.ID] = sh
	}
	s.resources = make(map[string]*domain.Resource, len(snap.Resources))
	for _, r := range snap.Resources {
		s.resources[r.ID] = r
	}
	s.incidents = make(map[string]*domain.Incident, len(snap.Incidents))
	for _, inc := range snap.Incidents {
		s.incidents[inc.ID] = inc
	}
	s.materials = make(map[string]*domain.Material, len(snap.Materials))
	for _, m := range snap.Materials {
		s.materials[m.ID] = m
	}
	s.handovers = make(map[string]*domain.Handover, len(snap.Handovers))
	for _, h := range snap.Handovers {
		s.handovers[h.ID] = h
	}
	s.transfers = make(map[string]*domain.Transfer, len(snap.Transfers))
	for _, t := range snap.Transfers {
		s.transfers[t.ID] = t
	}
	return nil
}

func collect[K comparable, V any](m map[K]V) []V {
	result := make([]V, 0, len(m))
	for _, v := range m {
		result = append(result, v)
	}
	return result
}
