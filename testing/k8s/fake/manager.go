package fake

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
)

// Manager is a fake implementation of manager.Manager.
// It wraps a fake cluster and provides the same interface as a real manager,
// allowing controllers to be built and started with automatic event handling.
type Manager struct {
	*Cluster

	mut       sync.RWMutex
	runnables []manager.Runnable
	started   bool
	log       logr.Logger
}

var _ manager.Manager = &Manager{}

// NewManager creates a new fake manager with the given scheme.
func NewManager(scheme *runtime.Scheme) manager.Manager {
	return &Manager{
		Cluster:   NewCluster(scheme),
		runnables: []manager.Runnable{},
		log:       log.Log.WithName("controller-runtime").WithName("fake"),
	}
}

// Add adds a runnable to the manager.
func (m *Manager) Add(run manager.Runnable) error {
	m.mut.Lock()
	defer m.mut.Unlock()

	if m.started {
		return errors.New("can't add runnable to started manager")
	}

	m.runnables = append(m.runnables, run)
	return nil
}

// Elected returns a closed channel (always elected for fake manager).
func (m *Manager) Elected() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// AddMetricsServerExtraHandler is not implemented for fake manager.
func (m *Manager) AddMetricsServerExtraHandler(path string, handler http.Handler) error {
	panic("unimplemented")
}

// AddHealthzCheck is not implemented for fake manager.
func (m *Manager) AddHealthzCheck(name string, check healthz.Checker) error {
	panic("unimplemented")
}

// AddReadyzCheck is not implemented for fake manager.
func (m *Manager) AddReadyzCheck(name string, check healthz.Checker) error {
	panic("unimplemented")
}

// Started returns true if the manager has been started.
func (m *Manager) Started() bool {
	m.mut.RLock()
	started := m.started
	m.mut.RUnlock()

	return started
}

// Start starts the manager and all registered runnables.
func (m *Manager) Start(ctx context.Context) error {
	m.mut.RLock()
	runnables := make([]manager.Runnable, len(m.runnables))
	copy(runnables, m.runnables)
	m.mut.RUnlock()

	// Start all runnables
	errCh := make(chan error, len(runnables))
	for _, r := range runnables {
		go func(runnable manager.Runnable) {
			if err := runnable.Start(ctx); err != nil {
				errCh <- err
			}
		}(r)
	}

	m.mut.Lock()
	m.started = true
	m.mut.Unlock()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case evt := <-m.rec.Events:
				m.log.Info(evt)
			case evt := <-m.evRec.Events:
				m.log.Info(evt)
			}
		}
	}()

	// Wait for context cancellation or error
	select {
	case <-ctx.Done():
		return nil
	case err := <-errCh:
		return err
	}
}

// GetWebhookServer is not implemented for fake manager.
// If testing webhooks, use envtest.
func (m *Manager) GetWebhookServer() webhook.Server {
	panic("unimplemented")
}

// GetLogger returns a logger.
func (m *Manager) GetLogger() logr.Logger {
	return m.log
}

// GetControllerOptions returns default controller options.
func (m *Manager) GetControllerOptions() config.Controller {
	return config.Controller{
		NeedLeaderElection: ptr.To(false),
		// Skip name validation since it only matters for reporting metrics/logs
		SkipNameValidation: ptr.To(true),
		// Always recover from panics in controllers to unblock cleanup
		RecoverPanic: ptr.To(true),
	}
}
