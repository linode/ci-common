package teststate

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
)

type TestState struct {
	t       *testing.T
	opts    TestStateOptions
	results []string
}

// TestStateOptions defines configuration options for the test state machine.
type TestStateOptions struct {
	// EventuallyTimeout is the maximum duration to wait for expected object state
	// during Eventually() calls. It defaults to 5 seconds if not set.
	EventuallyTimeout time.Duration
	// AlwaysTimeout is the duration to check for expected object state
	// during Always() calls. It defaults to 5 seconds if not set.
	AlwaysTimeout time.Duration
}

// NewTestState creates a new test state machine.
func NewTestState(t *testing.T, opts TestStateOptions) *TestState {
	t.Helper()

	if opts.EventuallyTimeout == 0 {
		opts.EventuallyTimeout = time.Second * 5
	}
	if opts.AlwaysTimeout == 0 {
		opts.AlwaysTimeout = time.Second * 5
	}

	ts := TestState{
		t:    t,
		opts: opts,
	}

	t.Cleanup(func() {
		for _, result := range ts.results {
			fmt.Println(result)
		}
	})

	return &ts
}

// Watch returns a Watcher for Kubernetes objects to require their eventual state.
// The provided cluster.Cluster's cache must be configured to watch all namespaces.
func (ts *TestState) Watch(cl cluster.Cluster) *Watcher {
	watch := Watcher{
		Cluster: cl,
		ts:      ts,
		gvks:    make(map[schema.GroupVersionKind]struct{}),
	}

	require.Eventually(ts.t, func() bool {
		return watch.GetCache().WaitForCacheSync(ts.t.Context())
	}, time.Second*5, time.Millisecond*100)

	return &watch
}
