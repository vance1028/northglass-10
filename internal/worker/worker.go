package worker

import (
	"log/slog"
	"sync"
	"time"

	"patrolstation/internal/service"
)

// Worker runs periodic background tasks: incident escalation and offline sync.
type Worker struct {
	svc          *service.Service
	escInterval  time.Duration
	syncInterval time.Duration
	logger       *slog.Logger
	done         chan struct{}
	wg           sync.WaitGroup
}

// New creates a Worker with the given intervals.
func New(svc *service.Service, escInterval, syncInterval time.Duration, logger *slog.Logger) *Worker {
	if logger == nil {
		logger = slog.Default()
	}
	if escInterval == 0 {
		escInterval = 30 * time.Second
	}
	if syncInterval == 0 {
		syncInterval = 10 * time.Second
	}
	return &Worker{
		svc:          svc,
		escInterval:  escInterval,
		syncInterval: syncInterval,
		logger:       logger,
		done:         make(chan struct{}),
	}
}

// Start launches the escalation and sync goroutines. Call Stop to shut down.
func (w *Worker) Start() {
	w.wg.Add(2)
	go w.escalationLoop()
	go w.syncLoop()
}

// Stop signals both goroutines to exit and waits for them.
func (w *Worker) Stop() {
	close(w.done)
	w.wg.Wait()
}

func (w *Worker) escalationLoop() {
	defer w.wg.Done()
	ticker := time.NewTicker(w.escInterval)
	defer ticker.Stop()
	for {
		select {
		case <-w.done:
			return
		case <-ticker.C:
			escalated := w.svc.CheckAndEscalate()
			if len(escalated) > 0 {
				w.logger.Info("escalation pass completed", "count", len(escalated), "ids", escalated)
			}
		}
	}
}

func (w *Worker) syncLoop() {
	defer w.wg.Done()
	ticker := time.NewTicker(w.syncInterval)
	defer ticker.Stop()
	for {
		select {
		case <-w.done:
			return
		case <-ticker.C:
			synced, err := w.svc.SyncOffline()
			if err != nil {
				w.logger.Error("offline sync failed", "error", err)
				continue
			}
			if len(synced) > 0 {
				w.logger.Info("offline sync completed", "count", len(synced))
			}
		}
	}
}

// RunOnce performs a single escalation + sync cycle synchronously.
// Intended for testing or manual triggers.
func (w *Worker) RunOnce() {
	w.svc.CheckAndEscalate()
	_, _ = w.svc.SyncOffline()
}
