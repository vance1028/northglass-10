package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"patrolstation/internal/domain"
	"patrolstation/internal/service"
	"patrolstation/internal/store"
)

func newTestHandler() (*Handler, *service.Service) {
	st := store.New("")
	svc := service.New(st, service.NewLoggingNotifier(nil), time.Now, 5*time.Minute, 4*time.Hour)
	return New(svc, nil), svc
}

func doRequest(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandler_CreateTaskAndDispatch(t *testing.T) {
	h, svc := newTestHandler()
	router := h.Router()

	rec := doRequest(t, router, "POST", "/api/tasks", map[string]string{
		"title":      "Daily Patrol",
		"station_id": "station-north",
		"created_by": "master-1",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create task status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var task domain.PatrolTask
	json.Unmarshal(rec.Body.Bytes(), &task)
	if task.ID == "" {
		t.Fatalf("task ID should not be empty")
	}

	// Error path: missing title
	rec = doRequest(t, router, "POST", "/api/tasks", map[string]string{
		"station_id": "station-north",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing title should return 400, got %d", rec.Code)
	}

	// Dispatch
	rec = doRequest(t, router, "POST", "/api/tasks/"+task.ID+"/dispatch", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("dispatch status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var dispatched domain.PatrolTask
	json.Unmarshal(rec.Body.Bytes(), &dispatched)
	if dispatched.Status != domain.TaskStatusDispatched {
		t.Fatalf("status = %q, want dispatched", dispatched.Status)
	}

	// Add shift
	start := time.Date(2026, 8, 16, 8, 0, 0, 0, time.UTC)
	rec = doRequest(t, router, "POST", "/api/tasks/"+task.ID+"/shifts", map[string]any{
		"leader_id":  "leader-1",
		"ranger_ids": []string{"ranger-1"},
		"start_time": start.Format(time.RFC3339),
		"end_time":   start.Add(4 * time.Hour).Format(time.RFC3339),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("add shift status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	_ = svc // keep svc reference
}

func TestHandler_ReserveResourceConflict(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Router()

	// Register resource
	rec := doRequest(t, router, "POST", "/api/resources", map[string]string{
		"type":       "vehicle",
		"name":       "Truck A",
		"station_id": "station-north",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register resource: %d; %s", rec.Code, rec.Body.String())
	}
	var res domain.Resource
	json.Unmarshal(rec.Body.Bytes(), &res)

	start := time.Date(2026, 8, 16, 8, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)

	// First reservation — should succeed
	rec = doRequest(t, router, "POST", "/api/resources/"+res.ID+"/reserve", map[string]any{
		"shift_id":   "shift-a",
		"start_time": start.Format(time.RFC3339),
		"end_time":   end.Format(time.RFC3339),
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("first reserve: %d; %s", rec.Code, rec.Body.String())
	}

	// Second reservation — overlapping, should get 409 Conflict
	overlapStart := start.Add(1 * time.Hour)
	overlapEnd := start.Add(3 * time.Hour)
	rec = doRequest(t, router, "POST", "/api/resources/"+res.ID+"/reserve", map[string]any{
		"shift_id":   "shift-b",
		"start_time": overlapStart.Format(time.RFC3339),
		"end_time":   overlapEnd.Format(time.RFC3339),
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflicting reserve status = %d, want %d; body: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}

	var conflictResp map[string]any
	json.Unmarshal(rec.Body.Bytes(), &conflictResp)
	if conflictResp["waiting"] != true {
		t.Fatalf("response should indicate waiting = true")
	}
}

func TestHandler_ReportIncident(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Router()

	rec := doRequest(t, router, "POST", "/api/incidents", map[string]any{
		"shift_id":    "shift-1",
		"reporter_id": "ranger-1",
		"station_id":  "station-north",
		"type":        "fire",
		"description": "Wildfire near ridge",
		"location":    "N48.2 E120.5",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("report incident: %d; %s", rec.Code, rec.Body.String())
	}
	var inc domain.Incident
	json.Unmarshal(rec.Body.Bytes(), &inc)
	if inc.Type != domain.IncidentTypeFire {
		t.Fatalf("type = %q, want fire", inc.Type)
	}
	if inc.Severity != domain.IncidentSeverityCritical {
		t.Fatalf("severity = %q, want critical", inc.Severity)
	}

	// Get incident
	rec = doRequest(t, router, "GET", "/api/incidents/"+inc.ID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get incident: %d", rec.Code)
	}

	// Acknowledge
	rec = doRequest(t, router, "POST", "/api/incidents/"+inc.ID+"/acknowledge", map[string]string{
		"reviewer_id": "master-1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("acknowledge: %d; %s", rec.Code, rec.Body.String())
	}

	// Review
	rec = doRequest(t, router, "POST", "/api/incidents/"+inc.ID+"/review", map[string]string{
		"reviewer_id": "master-1",
		"result":      "dispatched fire team",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("review: %d; %s", rec.Code, rec.Body.String())
	}

	// Error path: invalid type
	rec = doRequest(t, router, "POST", "/api/incidents", map[string]any{
		"shift_id": "shift-1",
		"type":     "",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid incident should return 400, got %d", rec.Code)
	}
}

func TestHandler_MaterialFlow(t *testing.T) {
	h, _ := newTestHandler()
	router := h.Router()

	// Register material
	rec := doRequest(t, router, "POST", "/api/materials", map[string]any{
		"name":       "GPS Unit",
		"sku":        "GPS-001",
		"station_id": "station-north",
		"quantity":   10,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register material: %d; %s", rec.Code, rec.Body.String())
	}
	var mat domain.Material
	json.Unmarshal(rec.Body.Bytes(), &mat)
	if mat.Quantity != 10 {
		t.Fatalf("quantity = %d, want 10", mat.Quantity)
	}

	// Requisition
	rec = doRequest(t, router, "POST", "/api/materials/"+mat.ID+"/requisition", map[string]any{
		"shift_id": "shift-1",
		"quantity": 3,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("requisition: %d; %s", rec.Code, rec.Body.String())
	}
	json.Unmarshal(rec.Body.Bytes(), &mat)
	if mat.Quantity != 7 {
		t.Fatalf("after requisition quantity = %d, want 7", mat.Quantity)
	}

	// Return
	rec = doRequest(t, router, "POST", "/api/materials/"+mat.ID+"/return", map[string]any{
		"shift_id": "shift-1",
		"quantity": 2,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("return: %d; %s", rec.Code, rec.Body.String())
	}
	json.Unmarshal(rec.Body.Bytes(), &mat)
	if mat.Quantity != 9 {
		t.Fatalf("after return quantity = %d, want 9", mat.Quantity)
	}

	// Error path: requisition more than available
	rec = doRequest(t, router, "POST", "/api/materials/"+mat.ID+"/requisition", map[string]any{
		"shift_id": "shift-1",
		"quantity": 100,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("over-requisition should return 409, got %d", rec.Code)
	}
}
