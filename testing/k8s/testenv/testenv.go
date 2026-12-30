package testenv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sync/errgroup"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/manager"
)

// TestEnv defines the interface for a test environment that can be used in tests.
type TestEnv[M manager.Runnable] interface {
	// Run safely sets up, runs, and tears down the test environment for a testing.M instance.
	Run(testingM)
	// Manager returns a running manager after Run is called.
	// It will return an error when invoked outside of tests or if scoped managers are enabled.
	Manager() (M, error)
	// NewManagerWith creates, sets up, starts, and returns a scoped manager after Run is called.
	// It will return an error when invoked outside of tests or if scoped managers are not enabled.
	NewManagerWith(*testing.T, ...CtrlOrWebhook[M]) (M, error)
}

// testingM is an interface that abstracts testing.M for use in TestEnv.Run.
type testingM interface {
	Run() int
}

// CtrlOrWebhook is an interface for types that define a method for setup with a manager.
type CtrlOrWebhook[M manager.Runnable] interface {
	SetupWithManager(mgr M) error
}

type testEnv[M manager.Runnable, E any] struct {
	// Package-level configuration
	setupMgr        SetupManager[M, E]
	requiresForMgr  []RequireForManager[M, E]
	requiresTimeout time.Duration
	scheme          *runtime.Scheme
	g               *errgroup.Group
	runCtx          func() context.Context
	runCtxCancel    context.CancelFunc
	exit            func(int, error)
	sigChan         chan os.Signal
	errOnInit       error
	errOnRun        error
	env             *envtest.Environment

	// Instance-level configuration
	opts *RunOptions[M, E]

	// Runtime state
	mgr    func() M
	newMgr func() M
}

// SetupManager configures a Manager and returns it without running it.
// It returns a generic type that satisfies manager.Runnable to support wrapping manager.Manager.
type SetupManager[M manager.Runnable, E any] func(manager.Manager, []E) (M, error)

// RequireForManager must return true in order to use the running Manager.
type RequireForManager[M manager.Runnable, E any] func(M, []E) bool

// New creates a configurable test environment factory for use in test suites.
// The returned factory will exit fatally if invalid options are provided.
func New[M manager.Runnable, E any](setup SetupManager[M, E], requires ...RequireForManager[M, E]) func(...RunOption[M, E]) TestEnv[M] {
	return func(opts ...RunOption[M, E]) TestEnv[M] {
		te := testEnv[M, E]{
			setupMgr:       setup,
			requiresForMgr: requires,
			// TODO(bmendoza): Make this configurable via options
			requiresTimeout: time.Second * 5,
			scheme:          runtime.NewScheme(),
			opts:            &RunOptions[M, E]{},
		}
		for _, opt := range opts {
			opt(te.opts)
		}

		if te.opts.scopedManagers && len(te.opts.suite) > 0 {
			te.errOnInit = errors.New("scoped managers cannot be used with ForSuite options")
		}
		if len(te.opts.webhooks) > 0 && !te.opts.useEnvTest {
			te.errOnInit = errors.New("webhooks require UseEnvTest to be enabled")
		}

		if !te.opts.silenceLogs {
			log.SetLogger(zap.New(zap.UseDevMode(true)))
		} else {
			log.SetLogger(zap.New(zap.WriteTo(io.Discard)))
		}

		te.setupRunContext()

		return &te
	}
}

// Create a cancellable context to manage the lifecycle of the test environment
// and use an errgroup to wait for cleanup tasks to complete before exiting.
func (te *testEnv[M, E]) setupRunContext() {
	ctx, cancel := context.WithCancel(context.Background())
	te.g, ctx = errgroup.WithContext(ctx)
	te.runCtx = func() context.Context {
		return ctx
	}
	te.runCtxCancel = cancel

	te.exit = func(code int, err error) {
		te.runCtxCleanup(err)
		os.Exit(code)
	}

	te.sigChan = make(chan os.Signal, 1)
	te.g.Go(func() error {
		signal.Notify(te.sigChan, syscall.SIGTERM, os.Interrupt)
		select {
		case <-ctx.Done():
		case sig := <-te.sigChan:
			fmt.Fprintf(os.Stderr, "syscall: received signal: %v, shutting down\n", sig)
			cancel()
		}
		signal.Stop(te.sigChan)
		close(te.sigChan)
		return nil
	})
}

func (te *testEnv[M, E]) runCtxCleanup(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %s\n", err.Error())
	}
	te.runCtxCancel()
	if err := te.g.Wait(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %s\n", err.Error())
	}
}

// Manager returns a running manager after Run is called.
// It will return an error when invoked outside of tests or if scoped managers are enabled.
func (te *testEnv[M, E]) Manager() (M, error) {
	if te.errOnInit != nil {
		return *new(M), te.errOnInit
	}
	if te.errOnRun != nil {
		return *new(M), te.errOnRun
	}
	if te.mgr == nil {
		if te.opts.scopedManagers {
			return *new(M), errors.New("unable to call Manager for scoped managers; call NewManagerWith")
		}
		return *new(M), errors.New("unable to call Manager outside of tests")
	}

	return te.mgr(), nil
}

// NewManagerWith creates, sets up, starts, and returns a scoped manager after Run is called.
// It will return an error when invoked outside of tests or if scoped managers are not enabled.
func (te *testEnv[M, E]) NewManagerWith(t *testing.T, cws ...CtrlOrWebhook[M]) (M, error) {
	t.Helper()

	if te.errOnRun != nil {
		return *new(M), te.errOnRun
	}

	if te.newMgr == nil {
		if !te.opts.scopedManagers {
			return *new(M), errors.New("unable to call NewManagerWith when scoped managers are disabled; call Manager")
		}
		return *new(M), errors.New("newMgr is not defined yet")
	}

	mgr := te.newMgr()

	for _, cw := range cws {
		if err := cw.SetupWithManager(mgr); err != nil {
			return *new(M), fmt.Errorf("SetupWithManager: %w", err)
		}
	}

	if err := te.runMgr(t.Context(), mgr); err != nil {
		return *new(M), fmt.Errorf("runMgr: %w", err)
	}

	return mgr, nil
}

func (te *testEnv[M, E]) runMgr(ctx context.Context, mgr M) error {
	if err := te.opts.withControllers(mgr); err != nil {
		return fmt.Errorf("WithController: %w", err)
	}

	if err := te.opts.withWebhooks(mgr); err != nil {
		return fmt.Errorf("WithWebhook: %w", err)
	}

	te.goWithRecover(func() error {
		return mgr.Start(ctx)
	})

	timer := time.NewTimer(te.requiresTimeout)
	defer timer.Stop()

TIMER_LOOP:
	for {
		select {
		case <-timer.C:
			return errors.New("timed out waiting for manager requirements")
		default:
			var failed bool
			for _, req := range te.requiresForMgr {
				if !req(mgr, te.opts.extensions) {
					failed = true
				}
			}
			if !failed {
				break TIMER_LOOP
			}
			time.Sleep(time.Millisecond * 100)
		}
	}

	return nil
}

// wraps errgroup.Go to recover from panics in goroutines
func (te *testEnv[M, E]) goWithRecover(fn func() error) {
	te.g.Go(func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		err = fn()
		return
	})
}

var (
	// The path prefix from the repository root to the TestMain entrypoint.
	rootPathPrefix string
)

func init() {
	// Locate the repository root by searching for .git
	cwd, err := os.Getwd()
	if err != nil {
		panic("Could not get current working directory")
	}

	var rootDirPath []string
	for {
		if _, err := os.Stat(path.Join(cwd, ".git")); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		if cwd == string(filepath.Separator) {
			panic("Could not find .git for repository")
		}
		cwd = path.Dir(cwd)
		rootDirPath = append(rootDirPath, "..")
	}
	rootPathPrefix = filepath.Join(rootDirPath...)
}
