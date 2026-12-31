package testenv

import (
	"syscall"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"
)

func Benchmark(b *testing.B) {
	for _, bc := range []struct {
		name string
		opts []RunOption[manager.Manager, any]
	}{
		{
			name: "FakeManager",
		},
		{
			name: "EnvTest",
			opts: []RunOption[manager.Manager, any]{
				WithLogs[manager.Manager, any](false),
				WithEnvTest[manager.Manager, any](true),
			},
		},
	} {
		b.Run(bc.name, func(b *testing.B) {
			var rBefore, rAfter syscall.Rusage

			// Capture resource usage before
			if err := syscall.Getrusage(syscall.RUSAGE_SELF, &rBefore); err != nil {
				b.Fatal(err)
			}

			b.ResetTimer()

			for range b.N {
				te := setupSutForBenchmark(b, bc.opts...)
				te.Run(testM{})
				if te.errOnRun != nil {
					b.Fail()
					continue
				}
			}

			b.StopTimer()

			// Capture resource usage after
			if err := syscall.Getrusage(syscall.RUSAGE_SELF, &rAfter); err != nil {
				b.Fatal(err)
			}

			reportResourceUsage(b, &rBefore, &rAfter)
		})
	}
}

func reportResourceUsage(b *testing.B, before, after *syscall.Rusage) {
	b.Helper()

	// Calculate deltas (convert to float64 to handle different platform types)
	userTime := float64(after.Utime.Sec-before.Utime.Sec) +
		float64(after.Utime.Usec-before.Utime.Usec)/1e6
	sysTime := float64(after.Stime.Sec-before.Stime.Sec) +
		float64(after.Stime.Usec-before.Stime.Usec)/1e6

	// Report comparable metrics
	b.ReportMetric(userTime/float64(b.N), "user-sec/op")
	b.ReportMetric(sysTime/float64(b.N), "sys-sec/op")
	b.ReportMetric(float64(after.Inblock-before.Inblock)/float64(b.N), "inblock/op")
	b.ReportMetric(float64(after.Oublock-before.Oublock)/float64(b.N), "outblock/op")
	b.ReportMetric(float64(after.Nvcsw-before.Nvcsw)/float64(b.N), "voluntary-ctx-switches/op")
	b.ReportMetric(float64(after.Nivcsw-before.Nivcsw)/float64(b.N), "involuntary-ctx-switches/op")
}

func setupSutForBenchmark(b *testing.B, opts ...RunOption[manager.Manager, any]) *testEnv[manager.Manager, any] {
	b.Helper()

	te, ok := New(nil, func(mgr manager.Manager, _ []any) bool {
		// Create an informer for namespaces
		cache := mgr.GetCache()
		if _, err := cache.GetInformer(b.Context(), &corev1.Namespace{}); err != nil {
			return false
		}
		// Create a namespace
		namespace := corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name: "benchmark",
			},
		}
		err := mgr.GetClient().Create(b.Context(), &namespace)
		if client.IgnoreAlreadyExists(err) != nil {
			return false
		}
		// Wait for the cache to sync
		if !cache.WaitForCacheSync(b.Context()) {
			return false
		}
		// Verify we can get the namespace from the cache
		if err := mgr.GetCache().Get(b.Context(), client.ObjectKeyFromObject(&namespace), &namespace); err != nil {
			return false
		}
		return true
	})(opts...).(*testEnv[manager.Manager, any])
	if !ok {
		panic("expected *testEnv type")
	}

	b.Cleanup(func() {
		te.runCtxCancel()
		if err := te.g.Wait(); err != nil {
			b.Fatalf("error while stopping test environment: %v", err)
		}
	})

	te.exit = func(code int, err error) {}

	return te
}
