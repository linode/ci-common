# fake

A testing package that provides fake implementations of Kubernetes controller-runtime interfaces, enabling easy and efficient testing of Kubernetes controllers and operators without requiring a real cluster.

## Overview

This package wraps [sigs.k8s.io/controller-runtime/pkg/client/fake](https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/client/fake) with additional functionality to support:
- Automatic informer event triggering on create/update/delete operations
- Realistic metadata management (UID, timestamps, generation)
- Full support for the standard controller-runtime builder pattern
- Fake manager, cluster, cache, and client implementations

## Features

- **Automatic Event Triggering**: Client operations automatically trigger informer events, enabling controller reconciliation in tests
- **Metadata Management**: Automatically sets and updates UIDs, creation timestamps, and generation counters
- **Status Subresource Support**: Properly handles status updates without incrementing generation
- **Finalizer Support**: Correctly implements deletion with finalizers and deletion timestamps
- **Standard Builder Pattern**: Works seamlessly with `ctrl.NewControllerManagedBy()`
- **Field Indexing**: Supports runtime field indexer additions via `IndexField()`

## Components

### Manager

A fake implementation of `manager.Manager` that wraps a fake cluster and provides automatic event handling for controllers.

```go
func NewManager(scheme *runtime.Scheme) manager.Manager
```

### Cluster

A fake implementation of `cluster.Cluster` that provides access to a fake client, cache, and other cluster resources.

```go
func NewCluster(scheme *runtime.Scheme) *Cluster
```

### Cache

A fake implementation of `cache.Cache` that manages informers and triggers events when objects are modified.

```go
func NewCache(scheme *runtime.Scheme) *fakeCache
```

### Client

A fake client with interceptors that trigger informer events and manage object metadata realistically.

```go
func NewClient(scheme *runtime.Scheme, opts ClientOptions) *fakeClient
```

## Usage

```go
func TestMyController(t *testing.T) {
    // Create scheme and register types
    scheme := runtime.NewScheme()
    utilruntime.Must(corev1.AddToScheme(scheme))
    
    // Create fake manager
    mgr := fake.NewManager(scheme)
    
    // Build your controller using standard pattern
    err := ctrl.NewControllerManagedBy(mgr).
        For(&corev1.ConfigMap{}).
        Complete(myReconciler)
    require.NoError(t, err)
    
    // Start the manager
    ctx, cancel := context.WithCancel(context.Background())
    defer cancel()
    go func() {
        require.NoError(t, mgr.Start(ctx))
    }()
    
    // Create objects - this automatically triggers reconciliation
    cm := &corev1.ConfigMap{
        ObjectMeta: metav1.ObjectMeta{
            Name:      "test-config",
            Namespace: "default",
        },
    }
    require.NoError(t, mgr.GetClient().Create(ctx, cm))
    
    // Your objects will be reconciled automatically!
}
```

## Behavior Details

### Metadata Management

- **UID**: Automatically generated on `Create()`
- **CreationTimestamp**: Automatically set on `Create()`
- **Generation**: Set to 1 on `Create()`, incremented on spec changes via `Update()` or `Patch()`
- **DeletionTimestamp**: Set when `Delete()` is called on objects with finalizers

### Generation Behavior

Generation is incremented when:
- The spec is modified via `Update()` or `Patch()`
- Metadata (labels, annotations) are changed

Generation is NOT incremented when:
- Status is updated via `Status().Update()` or `Status().Patch()`
- No actual changes are made to the object

### Finalizer Handling

- Objects with finalizers are not immediately deleted
- `DeletionTimestamp` is set when `Delete()` is called
- Object remains in storage until finalizers are removed
- Objects without finalizers are deleted immediately

## Limitations

- `GetHTTPClient()` and `GetConfig()` are not implemented (will panic)
- Webhook support is not available
- Metrics and health check handlers are not implemented

## See Also

- [controller-runtime fake client](https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/client/fake)
- [controller-runtime manager](https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/manager)
- [controller-runtime cache](https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/cache)
