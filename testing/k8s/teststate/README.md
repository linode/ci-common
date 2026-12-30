# teststate

This package provides utilities for observing and asserting the state of Kubernetes objects in tests. It includes helpers for watching resources, synchronizing state, and writing expressive test assertions for controllers.

## Features

- **Test State Machine**: Create a test state machine with `NewTestState()` to coordinate watching and validating Kubernetes objects
- **Object Watchers**: Watch specific Kubernetes resources and validate their eventual state
- **Type-Safe API**: Generic wrapper functions `When()`, `Eventually()`, and `Always()` provide compile-time type safety
- **Automatic Synchronization**: Automatically syncs watched objects from the cache before assertions
- **Eventually Consistent Assertions**: Built-in support for eventually-consistent assertions with configurable timeouts

## Usage

### Example

```go
ts := teststate.NewTestState(t, teststate.TestStateOptions{
    AssertionTimeout: 10 * time.Second,
})
defer ts.Test()

watcher := ts.Watch(cluster)

deployment := &appsv1.Deployment{
    ObjectMeta: metav1.ObjectMeta{
        Name:      "my-app",
        Namespace: "default",
    },
}

service := &corev1.Service{
    ObjectMeta: metav1.ObjectMeta{
        Name:      "my-app",
        Namespace: "default",
    },
}

// Create or update a Deployment with type-safe mutation
teststate.When(watcher, "creating deployment", deployment, 
    func(obj *appsv1.Deployment) {
        obj.Spec.Replicas = ptr.To(int32(3))
        obj.Spec.Selector = &metav1.LabelSelector{
            MatchLabels: map[string]string{"app": "my-app"},
        }
        obj.Spec.Template.Labels = map[string]string{"app": "my-app"}
        obj.Spec.Template.Spec.Containers = []corev1.Container{{
            Name:  "nginx",
            Image: "nginx:latest",
        }}
    })

// Create a Service with type-safe mutation
teststate.When(watcher, "creating service", service, 
    func(obj *corev1.Service) {
        obj.Spec.Selector = map[string]string{"app": "my-app"}
        obj.Spec.Ports = []corev1.ServicePort{{
            Port:       80,
            TargetPort: intstr.FromInt(8080),
        }}
    })

// Type-safe expectations with the object passed to the assertion
teststate.Eventually(watcher, "deployment is available", deployment, 
    func(t teststate.T, obj *appsv1.Deployment) {
        require.Equal(t, int32(3), *obj.Spec.Replicas)
        require.NotNil(t, obj.Status.Conditions)
    })

teststate.Eventually(watcher, "service has endpoints", service, 
    func(t teststate.T, obj *corev1.Service) {
        require.NotEmpty(t, obj.Spec.ClusterIP)
    })

teststate.Eventually(watcher, "controller sets finalizer", deployment, 
    func(t teststate.T, obj *appsv1.Deployment) {
        require.Contains(t, obj.Finalizers, "my-controller.example.com/finalizer")
    })
```

### Key Concepts

- **When[O client.Object](w *Watcher, desc string, obj O, fn func(T, O))**: Creates or updates a Kubernetes object and mutates it via a type-safe callback. The object is passed to the function, eliminating closure capture issues.

- **Eventually[O runtime.Object](w *Watcher, desc string, obj O, fn func(T, O))**: Validates object state after synchronizing from the cache. State must match assertions during the configured timeout.

- **Always[O runtime.Object](w *Watcher, desc string, obj O, fn func(O) bool)**: Validates object state after synchronizing from the cache. The provided function must always return true for the configured timeout duration.

- **NewList[T client.ObjectList](list T, options ...client.ListOption) List[T]**: Creates a list filter for watching multiple objects matching specific criteria (e.g., labels, namespace). The returned `List[T]` can be passed to `Expect()` to validate collections of objects.

- **List[T].Get() T**: Returns the typed list from a `List[T]` object. Use this in your assertion functions to access the list items.

- **Test()**: Executes all registered watchers and assertions with the configured timeout.

### Watching Lists of Objects

You can use `NewList` to watch and assert on collections of objects that match certain criteria:

```go
// Create a list filter for pods matching specific labels
podList := teststate.NewList(&corev1.PodList{}, 
    client.MatchingLabels(map[string]string{"app": "my-app"}),
    client.InNamespace("default"))

// Assert on the filtered list of pods
teststate.Expect(watcher, "all pods are running", podList, 
    func(t teststate.T, list teststate.List[*corev1.PodList]) {
        pods := list.Get()
        require.Len(t, pods.Items, 3, "expected 3 pods")
        
        for _, pod := range pods.Items {
            require.Equal(t, corev1.PodRunning, pod.Status.Phase)
            require.Contains(t, pod.Labels, "app")
        }
    })

// Multiple assertions on the same list
teststate.Expect(watcher, "pods have correct owner reference", podList,
    func(t teststate.T, list teststate.List[*corev1.PodList]) {
        pods := list.Get()
        for _, pod := range pods.Items {
            require.Len(t, pod.OwnerReferences, 1)
            require.Equal(t, "ReplicaSet", pod.OwnerReferences[0].Kind)
        }
    })
```

The list is automatically synchronized from the cache before each assertion, ensuring you're always validating the latest state.
