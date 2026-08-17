package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"patrolstation/internal/domain"
	"patrolstation/internal/service"
	"patrolstation/internal/store"
)

// Handler exposes all patrol station operations over HTTP.
type Handler struct {
	svc    *service.Service
	logger *slog.Logger
}

// New creates a Handler wired to the given service.
func New(svc *service.Service, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{svc: svc, logger: logger}
}

// Router builds the HTTP mux with all patrol station endpoints.
func (h *Handler) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", h.health)

	mux.HandleFunc("POST /api/tasks", h.createTask)
	mux.HandleFunc("GET /api/tasks/{id}", h.getTask)
	mux.HandleFunc("POST /api/tasks/{id}/dispatch", h.dispatchTask)
	mux.HandleFunc("POST /api/tasks/{id}/shifts", h.addShift)

	mux.HandleFunc("GET /api/shifts/{id}", h.getShift)
	mux.HandleFunc("POST /api/shifts/{id}/start", h.startShift)
	mux.HandleFunc("POST /api/shifts/{id}/complete", h.completeShift)

	mux.HandleFunc("POST /api/resources", h.registerResource)
	mux.HandleFunc("GET /api/resources/{id}", h.getResource)
	mux.HandleFunc("POST /api/resources/{id}/reserve", h.reserveResource)
	mux.HandleFunc("DELETE /api/reservations/{id}", h.releaseReservation)

	mux.HandleFunc("POST /api/incidents", h.reportIncident)
	mux.HandleFunc("GET /api/incidents/{id}", h.getIncident)
	mux.HandleFunc("POST /api/incidents/{id}/acknowledge", h.acknowledgeIncident)
	mux.HandleFunc("POST /api/incidents/{id}/review", h.reviewIncident)
	mux.HandleFunc("POST /api/incidents/sync", h.syncOffline)

	mux.HandleFunc("POST /api/materials", h.registerMaterial)
	mux.HandleFunc("GET /api/materials/{id}", h.getMaterial)
	mux.HandleFunc("POST /api/materials/{id}/requisition", h.requisitionMaterial)
	mux.HandleFunc("POST /api/materials/{id}/return", h.returnMaterial)

	mux.HandleFunc("POST /api/handovers", h.initiateHandover)
	mux.HandleFunc("GET /api/handovers/{id}", h.getHandover)
	mux.HandleFunc("POST /api/handovers/{id}/scan-badge", h.scanBadge)
	mux.HandleFunc("POST /api/handovers/{id}/verify-material", h.verifyMaterial)
	mux.HandleFunc("POST /api/handovers/{id}/complete", h.completeHandover)

	mux.HandleFunc("POST /api/transfers", h.requestTransfer)
	mux.HandleFunc("GET /api/transfers/{id}", h.getTransfer)
	mux.HandleFunc("POST /api/transfers/{id}/sign", h.signTransfer)
	mux.HandleFunc("POST /api/transfers/{id}/reject", h.rejectTransfer)

	return mux
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ---------- Task ----------

func (h *Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		StationID   string `json:"station_id"`
		CreatedBy   string `json:"created_by"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	task, err := h.svc.CreateTask(service.CreateTaskRequest{
		Title:       req.Title,
		Description: req.Description,
		StationID:   req.StationID,
		CreatedBy:   req.CreatedBy,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (h *Handler) getTask(w http.ResponseWriter, r *http.Request) {
	task, err := h.svc.GetTask(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) dispatchTask(w http.ResponseWriter, r *http.Request) {
	task, err := h.svc.DispatchTask(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) addShift(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LeaderID  string   `json:"leader_id"`
		RangerIDs []string `json:"ranger_ids"`
		StartTime string   `json:"start_time"`
		EndTime   string   `json:"end_time"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	startTime, err := time.Parse(time.RFC3339, req.StartTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid start_time")
		return
	}
	endTime, err := time.Parse(time.RFC3339, req.EndTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid end_time")
		return
	}
	shift, err := h.svc.AddShift(service.AddShiftRequest{
		TaskID:    r.PathValue("id"),
		LeaderID:  req.LeaderID,
		RangerIDs: req.RangerIDs,
		StartTime: startTime,
		EndTime:   endTime,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, shift)
}

// ---------- Shift ----------

func (h *Handler) getShift(w http.ResponseWriter, r *http.Request) {
	shift, err := h.svc.GetShift(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, shift)
}

func (h *Handler) startShift(w http.ResponseWriter, r *http.Request) {
	shift, err := h.svc.StartShift(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, shift)
}

func (h *Handler) completeShift(w http.ResponseWriter, r *http.Request) {
	shift, err := h.svc.CompleteShift(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, shift)
}

// ---------- Resource ----------

func (h *Handler) registerResource(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type      string `json:"type"`
		Name      string `json:"name"`
		StationID string `json:"station_id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := h.svc.RegisterResource(service.RegisterResourceRequest{
		Type:      domain.ResourceType(req.Type),
		Name:      req.Name,
		StationID: req.StationID,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (h *Handler) getResource(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.GetResource(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) reserveResource(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ShiftID   string `json:"shift_id"`
		StartTime string `json:"start_time"`
		EndTime   string `json:"end_time"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	startTime, err := time.Parse(time.RFC3339, req.StartTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid start_time")
		return
	}
	endTime, err := time.Parse(time.RFC3339, req.EndTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid end_time")
		return
	}
	result, err := h.svc.ReserveResource(service.ReserveRequest{
		ResourceID:     r.PathValue("id"),
		ShiftID:        req.ShiftID,
		StartTime:      startTime,
		EndTime:        endTime,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if result.Waiting {
		writeJSON(w, http.StatusConflict, map[string]any{
			"reservation": result.Reservation,
			"conflict":    result.Conflict,
			"waiting":     true,
			"message":     "resource is occupied for the requested window; reservation entered waiting queue",
		})
		return
	}
	writeJSON(w, http.StatusCreated, result.Reservation)
}

func (h *Handler) releaseReservation(w http.ResponseWriter, r *http.Request) {
	released, promoted, err := h.svc.ReleaseReservation(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	resp := map[string]any{"released": released}
	if promoted != nil {
		resp["promoted"] = promoted
	}
	writeJSON(w, http.StatusOK, resp)
}

// ---------- Incident ----------

func (h *Handler) reportIncident(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientID    string `json:"client_id"`
		ShiftID     string `json:"shift_id"`
		ReporterID  string `json:"reporter_id"`
		StationID   string `json:"station_id"`
		Type        string `json:"type"`
		Description string `json:"description"`
		Location    string `json:"location"`
		ReportedAt  string `json:"reported_at"`
		Offline     bool   `json:"offline"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var reportedAt time.Time
	if req.ReportedAt != "" {
		var err error
		reportedAt, err = time.Parse(time.RFC3339, req.ReportedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid reported_at")
			return
		}
	}
	inc, err := h.svc.ReportIncident(service.ReportIncidentRequest{
		ClientID:       req.ClientID,
		ShiftID:        req.ShiftID,
		ReporterID:     req.ReporterID,
		StationID:      req.StationID,
		Type:           domain.IncidentType(req.Type),
		Description:    req.Description,
		Location:       req.Location,
		ReportedAt:     reportedAt,
		Offline:        req.Offline,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, inc)
}

func (h *Handler) getIncident(w http.ResponseWriter, r *http.Request) {
	inc, err := h.svc.GetIncident(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, inc)
}

func (h *Handler) acknowledgeIncident(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ReviewerID string `json:"reviewer_id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	inc, err := h.svc.AcknowledgeIncident(r.PathValue("id"), req.ReviewerID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, inc)
}

func (h *Handler) reviewIncident(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ReviewerID string `json:"reviewer_id"`
		Result     string `json:"result"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	inc, err := h.svc.ReviewIncident(r.PathValue("id"), req.ReviewerID, req.Result)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, inc)
}

func (h *Handler) syncOffline(w http.ResponseWriter, r *http.Request) {
	synced, err := h.svc.SyncOffline()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"synced": synced})
}

// ---------- Material ----------

func (h *Handler) registerMaterial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		SKU       string `json:"sku"`
		StationID string `json:"station_id"`
		Quantity  int    `json:"quantity"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mat, err := h.svc.RegisterMaterial(service.RegisterMaterialRequest{
		Name:      req.Name,
		SKU:       req.SKU,
		StationID: req.StationID,
		Quantity:  req.Quantity,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, mat)
}

func (h *Handler) getMaterial(w http.ResponseWriter, r *http.Request) {
	mat, err := h.svc.GetMaterial(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, mat)
}

func (h *Handler) requisitionMaterial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ShiftID  string `json:"shift_id"`
		Quantity int    `json:"quantity"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mat, err := h.svc.RequisitionMaterial(r.PathValue("id"), req.ShiftID, req.Quantity)
	if err != nil {
		if errors.Is(err, domain.ErrInsufficientMaterial) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, mat)
}

func (h *Handler) returnMaterial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ShiftID  string `json:"shift_id"`
		Quantity int    `json:"quantity"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	mat, err := h.svc.ReturnMaterial(r.PathValue("id"), req.ShiftID, req.Quantity)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, mat)
}

// ---------- Handover ----------

func (h *Handler) initiateHandover(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OutgoingShiftID string   `json:"outgoing_shift_id"`
		IncomingShiftID string   `json:"incoming_shift_id"`
		StationID       string   `json:"station_id"`
		MaterialIDs     []string `json:"material_ids"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ho, err := h.svc.InitiateHandover(service.InitiateHandoverRequest{
		OutgoingShiftID: req.OutgoingShiftID,
		IncomingShiftID: req.IncomingShiftID,
		StationID:       req.StationID,
		MaterialIDs:     req.MaterialIDs,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, ho)
}

func (h *Handler) getHandover(w http.ResponseWriter, r *http.Request) {
	ho, err := h.svc.GetHandover(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ho)
}

func (h *Handler) scanBadge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BadgeToken string `json:"badge_token"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ho, err := h.svc.ScanBadge(r.PathValue("id"), req.BadgeToken)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ho)
}

func (h *Handler) verifyMaterial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MaterialID string `json:"material_id"`
		Verified   bool   `json:"verified"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ho, err := h.svc.VerifyMaterial(r.PathValue("id"), req.MaterialID, req.Verified)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ho)
}

func (h *Handler) completeHandover(w http.ResponseWriter, r *http.Request) {
	ho, err := h.svc.CompleteHandover(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, domain.ErrMissingMaterials) {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":         err.Error(),
				"missing_items": ho.MissingItems,
				"status":        ho.Status,
			})
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ho)
}

// ---------- Transfer ----------

func (h *Handler) requestTransfer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FromStationID string `json:"from_station_id"`
		ToStationID   string `json:"to_station_id"`
		ResourceType  string `json:"resource_type"`
		ResourceID    string `json:"resource_id"`
		RequestedBy   string `json:"requested_by"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t, err := h.svc.RequestTransfer(service.RequestTransferRequest{
		FromStationID: req.FromStationID,
		ToStationID:   req.ToStationID,
		ResourceType:  domain.ResourceType(req.ResourceType),
		ResourceID:    req.ResourceID,
		RequestedBy:   req.RequestedBy,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (h *Handler) getTransfer(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.GetTransfer(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *Handler) signTransfer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MasterID     string `json:"master_id"`
		IsFromMaster bool   `json:"is_from_master"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t, err := h.svc.SignTransfer(r.PathValue("id"), req.MasterID, req.IsFromMaster)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (h *Handler) rejectTransfer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MasterID string `json:"master_id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	t, err := h.svc.RejectTransfer(r.PathValue("id"), req.MasterID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// ---------- helpers ----------

func decodeBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// IsNotFound reports whether the error is a store not-found error.
func IsNotFound(err error) bool {
	return errors.Is(err, store.ErrNotFound)
}
