package fake_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/linode/ci-common/testing/k8s/fake"
)

func TestCluster(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	cluster := fake.NewCluster(scheme)

	require.NotNil(t, cluster.GetCache(), "GetCache should not return nil")
	require.NotNil(t, cluster.GetScheme(), "GetScheme should not return nil")
	require.NotNil(t, cluster.GetClient(), "GetClient should not return nil")
	require.Equal(t, cluster.GetFieldIndexer(), cluster.GetCache(), "GetFieldIndexer should return the cache")
	require.Equal(t, cluster.GetAPIReader(), cluster.GetClient(), "GetAPIReader should return the client")
	require.NotNil(t, cluster.GetEventRecorderFor("test-recorder"), "GetEventRecorderFor should not return nil")
	require.NotNil(t, cluster.GetRESTMapper(), "GetRESTMapper should not return nil")
}
