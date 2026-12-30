package fake

import (
	"context"
	"net/http"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/events"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/recorder"
	"sigs.k8s.io/controller-runtime/pkg/webhook/conversion"
)

// Cluster is a fake implementation of cluster.Cluster.
type Cluster struct {
	fch   *fakeCache
	fcl   *fakeClient
	rec   *record.FakeRecorder
	evRec *events.FakeRecorder
}

var _ cluster.Cluster = &Cluster{}

// NewCluster creates a new fake Cluster.
func NewCluster(scheme *runtime.Scheme) *Cluster {
	fch := NewCache(scheme)

	return &Cluster{
		fch: fch,
		fcl: NewClient(scheme, ClientOptions{
			Cache:            fch,
			EnableRESTMapper: true,
		}),
		rec:   record.NewFakeRecorder(100),
		evRec: events.NewFakeRecorder(100),
	}
}

// GetHTTPClient is not implemented for fake cluster.
func (c *Cluster) GetHTTPClient() *http.Client {
	panic("unimplemented")
}

// GetConfig is not implemented for fake cluster.
func (c *Cluster) GetConfig() *rest.Config {
	panic("unimplemented")
}

// GetConverterRegistry is not implemented for fake cluster.
func (c *Cluster) GetConverterRegistry() conversion.Registry {
	panic("unimplemented")
}

// GetCache returns the fake cache.
func (c *Cluster) GetCache() cache.Cache {
	return c.fch
}

// GetScheme returns the scheme.
func (c *Cluster) GetScheme() *runtime.Scheme {
	return c.fcl.Scheme()
}

// GetClient returns the fake client with event triggering.
func (c *Cluster) GetClient() client.Client {
	return c.fcl
}

// GetFieldIndexer returns the field indexer.
func (c *Cluster) GetFieldIndexer() client.FieldIndexer {
	return c.fch
}

// GetEventRecorder returns the event recorder.
// Name is unused since the backing events.FakeRecorder does not log.
func (c *Cluster) GetEventRecorder(_ string) recorder.EventRecorder {
	return c.evRec
}

// GetEventRecorderFor returns the event recorder.
func (c *Cluster) GetEventRecorderFor(name string) record.EventRecorder {
	return c.rec.WithLogger(log.Log.WithName(name))
}

// GetRESTMapper returns the REST mapper.
func (c *Cluster) GetRESTMapper() meta.RESTMapper {
	return c.fcl.RESTMapper()
}

// RegisterClusterScopedResource registers a resource as cluster-scoped with the REST mapper.
// This is needed to configure the fake manager's REST mapper to handle events for cluster-scoped resources.
func (c *Cluster) RegisterClusterScopedResource(obj client.Object) error {
	gvk, err := apiutil.GVKForObject(obj, c.fcl.Scheme())
	if err != nil {
		return err
	}

	c.fcl.DefaultRESTMapper().Add(gvk, meta.RESTScopeRoot)
	return nil
}

// GetAPIReader returns the API reader.
func (c *Cluster) GetAPIReader() client.Reader {
	return c.fcl
}

// Start is a no-op for fake cluster.
func (c *Cluster) Start(ctx context.Context) error {
	return nil
}
