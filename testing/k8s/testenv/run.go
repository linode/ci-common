package testenv

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/config"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/manager"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	"github.com/linode/ci-common/testing/k8s/fake"
)

// Run safely handles set up and cleanup of a test environment for
// Go standard library tests belonging to an instance of testing.M.
func (te *testEnv[M, E]) Run(tm testingM) {
	if te.errOnInit != nil {
		te.errOnRun = te.errOnInit
		te.exit(1, te.errOnInit)
		return
	}

	te.errOnRun = nil

	scheme, err := te.newScheme()
	if err != nil {
		te.errOnRun = err
		te.exit(1, te.errOnRun)
		return
	}
	te.scheme = scheme

	run := te.runWithEnvTest
	if !te.opts.useEnvTest {
		run = te.runWithFakeManager
	}

	if err := run(); err != nil {
		te.errOnRun = err
		te.exit(1, te.errOnRun)
		return
	}

	te.exit(tm.Run(), nil)
}

func (te *testEnv[M, E]) runWithFakeManager() error {
	return te.setupManagerFactory(func() (manager.Manager, error) {
		scheme, err := te.newScheme()
		if err != nil {
			return nil, err
		}
		mgr := fake.NewManager(scheme)
		fm, ok := mgr.(*fake.Manager)
		if !ok {
			return nil, fmt.Errorf("fake.Manager cannot be cast to *fake.Manager")
		}
		for _, obj := range te.opts.clusterScopedResources {
			if err := fm.RegisterClusterScopedResource(obj); err != nil {
				return nil, fmt.Errorf("RegisterClusterScopedResource: %w", err)
			}
		}
		return fm, nil
	})
}

func (te *testEnv[M, E]) runWithEnvTest() error {
	if err := te.setupEnvTest(te.runCtx()); err != nil {
		return fmt.Errorf("setupEnvTest: %w", err)
	}

	mgrOpts := manager.Options{
		Scheme:                 te.scheme,
		HealthProbeBindAddress: "0",
		Metrics: metricsserver.Options{
			BindAddress: "0",
		},
		GracefulShutdownTimeout: ptr.To(time.Duration(0)),
		Controller: config.Controller{
			NeedLeaderElection: ptr.To(false),
			// Skip name validation since it only matters for reporting metrics/logs
			SkipNameValidation: ptr.To(true),
			// Always recover from panics in controllers to unblock cleanup
			RecoverPanic: ptr.To(true),
		},
		Logger: log.Log,
	}
	if len(te.opts.webhooks) > 0 {
		mgrOpts.WebhookServer = webhook.NewServer(webhook.Options{
			Port:    te.env.WebhookInstallOptions.LocalServingPort,
			CertDir: te.env.WebhookInstallOptions.LocalServingCertDir,
		})
	}

	return te.setupManagerFactory(func() (manager.Manager, error) {
		scheme, err := te.newScheme()
		if err != nil {
			return nil, err
		}
		opts := mgrOpts
		opts.Scheme = scheme

		return manager.New(te.env.Config, opts)
	})
}

func (te *testEnv[M, E]) newScheme() (*runtime.Scheme, error) {
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return nil, fmt.Errorf("client-go scheme: %w", err)
	}
	if err := te.opts.withScheme(scheme); err != nil {
		return nil, fmt.Errorf("WithScheme: %w", err)
	}

	return scheme, nil
}

func (te *testEnv[M, E]) setupEnvTest(ctx context.Context) error {
	env, err := te.createEnvTestEnvironment()
	if err != nil {
		return fmt.Errorf("createEnvTestEnvironment: %w", err)
	}

	te.env = env

	if _, err := env.Start(); err != nil {
		return fmt.Errorf("envtest.Environment.Start: %w", err)
	}

	context.AfterFunc(ctx, func() {
		te.goWithRecover(env.Stop)
	})

	return nil
}

func (te *testEnv[M, E]) createEnvTestEnvironment() (*envtest.Environment, error) {
	env := envtest.Environment{
		Scheme: te.scheme,
		CRDInstallOptions: envtest.CRDInstallOptions{
			Scheme: te.scheme,
		},
		ErrorIfCRDPathMissing: true,
	}

	// Configure CRD install paths from environment variable
	crdInstallPaths := strings.Split(os.Getenv(EnvTestCRDInstallPathsEnv), ",")
	for _, pth := range crdInstallPaths {
		pth = strings.TrimSpace(pth)
		env.CRDInstallOptions.Paths = append(
			env.CRDInstallOptions.Paths,
			filepath.Join(rootPathPrefix, pth),
		)
	}

	// Configure webhook install paths from environment variable
	if len(te.opts.webhooks) > 0 {
		webhookInstallPaths := strings.Split(os.Getenv(EnvTestWebhookInstallPathsEnv), ",")
		if len(webhookInstallPaths) == 0 {
			return nil, fmt.Errorf("unable to run EnvTest with webhooks: set %q to comma-separated relative paths to webhook manifests", EnvTestWebhookInstallPathsEnv)
		}
		for _, pth := range webhookInstallPaths {
			pth = strings.TrimSpace(pth)
			env.WebhookInstallOptions.Paths = append(
				env.WebhookInstallOptions.Paths,
				filepath.Join(rootPathPrefix, pth),
			)
		}
		env.WebhookInstallOptions.LocalServingHost = net.IPv4(127, 0, 0, 1).String()
	}

	// Configure binary assets path from environment variable
	envtestBinPath := os.Getenv(EnvTestBinaryAssetsPathEnv)

	if envtestBinPath == "" {
		// If standard kubebuilder env vars are set, honor them
		if os.Getenv("KUBEBUILDER_ASSETS") != "" || (os.Getenv("TEST_ASSET_KUBE_APISERVER") != "" && os.Getenv("TEST_ASSET_ETCD") != "") {
			return &env, nil
		}

		// Otherwise, download binaries to a temp directory
		env.DownloadBinaryAssets = true

		return &env, nil
	}

	env.BinaryAssetsDirectory = filepath.Join(rootPathPrefix, envtestBinPath)

	// Verify that the configured binary path exists, since envtest won't create it
	//nolint: gosec // This is a test utility, so it's not a risk to read an arbitrary path from an environment variable
	if _, err := os.Stat(env.BinaryAssetsDirectory); err != nil {
		return nil, fmt.Errorf("envtest binary assets path %q does not exist", env.BinaryAssetsDirectory)
	}

	// Verify that both binaries exist; if either is missing, we should download
	for _, bin := range []string{"etcd", "kube-apiserver", "kubectl"} {
		//nolint: gosec // This is a test utility, so it's not a risk to read an arbitrary path from an environment variable
		if _, err := os.Stat(filepath.Join(env.BinaryAssetsDirectory, bin)); err != nil {
			env.DownloadBinaryAssets = true
		}
	}

	return &env, nil
}

func (te *testEnv[M, E]) setupManagerFactory(newBaseMgr func() (manager.Manager, error)) error {
	newMgr := func() (M, error) {
		mgr, err := newBaseMgr()
		if err != nil {
			return *new(M), fmt.Errorf("manager.New: %w", err)
		}
		if te.setupMgr == nil {
			if mgrAsM, ok := mgr.(M); ok {
				return mgrAsM, nil
			}
			return *new(M), fmt.Errorf("manager cannot be cast to M")
		}
		runnable, err := te.setupMgr(mgr, te.opts.extensions)
		if err != nil {
			return *new(M), fmt.Errorf("setupMgr: %w", err)
		}
		return runnable, nil
	}

	// Create and run a manager instance to confirm it can start successfully
	mgr, err := newMgr()
	if err != nil {
		return fmt.Errorf("newMgr: %w", err)
	}
	if err := te.runMgr(te.runCtx(), mgr); err != nil {
		return fmt.Errorf("runMgr: %w", err)
	}
	if len(te.opts.suite) > 0 {
		if err := te.opts.forSuite(mgr); err != nil {
			return fmt.Errorf("ForSuite: %w", err)
		}
	}

	if te.opts.scopedManagers {
		te.newMgr = func() M {
			mgr, err := newMgr()
			if err != nil {
				te.exit(1, fmt.Errorf("newMgr: %w", err))
			}
			return mgr
		}
		return nil
	}

	te.mgr = func() M {
		return mgr
	}

	return nil
}
