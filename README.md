# Patrol Station Service

A production-grade Go backend for forest patrol station management, covering the three-level
role hierarchy (station master → team leader → forest ranger) and five core entity types:
patrol tasks, patrol vehicles/drones, incident reports, and material inventory.

## Domain Overview

| Entity | Description |
|--------|-------------|
| Patrol Task | Daily mission issued by a station master, split into shifts by a team leader |
| Shift | A work period with assigned rangers, vehicles, and drones |
| Resource | A vehicle or drone with a time-windowed reservation queue |
| Incident | An event report with severity-based escalation (fire/poaching → 5 min, normal → 4 h) |
| Material | Stock-kept supplies with requisition/return tracking |
| Handover | Shift handover with badge scan and material checklist verification |
| Transfer | Cross-station resource borrowing requiring both masters' co-signature |

## Business Rules Enforced

1. **Resource exclusivity**: Vehicles and drones are occupied by one shift per time window;
   conflicting reservations enter a waiting queue ordered by submission timestamp (no silent overwrite).
2. **Critical incident SLA**: Fire and poaching incidents trigger immediate SMS + station master
   notification; auto-escalation if not acknowledged within 5 minutes.
3. **Normal incident SLA**: Team leader must review within 4 hours; overdue incidents auto-escalate.
4. **Cross-station co-sign**: Transfers become active only when both station masters sign.
5. **Handover gate**: Badge scan + full material checklist verification required; missing items block.
6. **Offline resilience**: Offline incidents are locally queued, synced by timestamp order on recovery;
   duplicate client IDs are idempotent with original report time preserved.

## Running the Service

```bash
# Build and run directly
go build -o patrolstation ./cmd/server
./patrolstation

# Or run without binary
go run ./cmd/server
```

The service listens on port **58986** by default. Override with `PORT` env var.

## Docker

```bash
# Build (supports linux/amd64 and linux/arm64)
docker build -t patrolstation .

# Run
docker run -p 58986:58986 patrolstation

# Multi-arch build
docker buildx build --platform linux/amd64,linux/arm64 -t patrolstation .
```

## Configuration

All settings use environment variables with defaults:

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `58986` | HTTP listen port |
| `DATA_FILE` | _(empty)_ | JSON persistence file path |
| `ESCALATION_INTERVAL` | `30s` | Escalation check interval |
| `SYNC_INTERVAL` | `10s` | Offline sync interval |
| `FIRE_POACHING_SLA` | `5m` | Critical incident acknowledgement SLA |
| `NORMAL_REVIEW_SLA` | `4h` | Normal incident review SLA |
| `SMS_ALERT_ENABLED` | `true` | Enable SMS alerts |

## API Endpoints

### Tasks
- `POST /api/tasks` — Create a patrol task (station master)
- `GET /api/tasks/{id}` — Get task details
- `POST /api/tasks/{id}/dispatch` — Dispatch task to team leader
- `POST /api/tasks/{id}/shifts` — Add a shift with rangers and time window

### Shifts
- `GET /api/shifts/{id}` — Get shift details
- `POST /api/shifts/{id}/start` — Start a shift
- `POST /api/shifts/{id}/complete` — Complete a shift

### Resources (Vehicles / Drones)
- `POST /api/resources` — Register a vehicle or drone
- `GET /api/resources/{id}` — Get resource details
- `POST /api/resources/{id}/reserve` — Reserve a resource (returns 409 + conflict info if waiting)
- `DELETE /api/reservations/{id}` — Release a reservation (promotes next in queue)

### Incidents
- `POST /api/incidents` — Report an incident (supports `offline` flag and `Idempotency-Key` header)
- `GET /api/incidents/{id}` — Get incident details
- `POST /api/incidents/{id}/acknowledge` — Acknowledge an incident
- `POST /api/incidents/{id}/review` — Review an incident
- `POST /api/incidents/sync` — Trigger offline sync manually

### Materials
- `POST /api/materials` — Register a material item
- `GET /api/materials/{id}` — Get material details
- `POST /api/materials/{id}/requisition` — Requisition material (409 if insufficient)
- `POST /api/materials/{id}/return` — Return material

### Handovers
- `POST /api/handovers` — Initiate a shift handover with material checklist
- `GET /api/handovers/{id}` — Get handover details
- `POST /api/handovers/{id}/scan-badge` — Scan badge token
- `POST /api/handovers/{id}/verify-material` — Verify a material in checklist
- `POST /api/handovers/{id}/complete` — Complete handover (409 + missing items if blocked)

### Transfers
- `POST /api/transfers` — Request cross-station transfer
- `GET /api/transfers/{id}` — Get transfer details
- `POST /api/transfers/{id}/sign` — Sign a transfer (active only when both masters sign)
- `POST /api/transfers/{id}/reject` — Reject a transfer

### Health
- `GET /api/health` — Service health check

## Testing

```bash
go test -timeout=120s -count=1 ./...
```

Tests cover normal paths, error paths, state transitions, concurrent resource conflicts,
offline sync with timestamp ordering, escalation SLAs, and idempotency.
