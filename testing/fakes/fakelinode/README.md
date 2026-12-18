# Fake Linode API

`fakelinode` is an in-memory implementation of a subset of the linodego v3 client interface for tests. It is currently only used to test a subset of operations around volumes.

All list methods support pagination in ID order: a positive page selects one
page, while an unspecified page returns all results. The default page size is
100, with a maximum of 500. They update pagination metadata in the supplied
options. A nonempty filter returns an error because filtering is not implemented.

## Helper methods

* `Inject` adds a `fakelinode.Instance`, volume, or region. Duplicate injections return an error. Instances hold their disks and configs in maps keyed by ID. The injected resource will have its `created` field set.

* `Mutate` modifies and returns an instance or volume. Use an instance callback to add or remove its disks and configs. The modified resource will have its `updated` field set. Returned volumes do not share nested state with the fake; instances may.

* `Remove` deletes a resource using its type and ID. Removing a missing resource returns a Linode not-found error.

* `InjectFault` triggers an error for a matched API interaction. Fault rules are matched before resource lookup, so a retained rule can still affect calls for a removed ID. Faults are currently not removed when a resource is deleted.

## HTTP adapter

The adapter has no authentication and is intended for local tests only. State is shared by clients and reset when the process restarts. It seeds one region, `us-test`, with Linodes and Block Storage Encryption capabilities.

Supported v4 endpoints are region list and get; instance create, get, and delete;
instance configuration create; and volume create, list, get, update, resize,
attach, and delete. Instance and configuration support is limited to the fields
needed for volume attachment; config IDs are allocated per instance, and
attachment does not update configuration devices.
Deleting an instance detaches its volumes. List pagination is supported, but
filtering is not. Unsupported endpoints return an error and are never forwarded
to the real API. The fake creates volumes immediately active; it does not model
all API defaults, validation, or asynchronous behavior. In particular, a volume
created with no size retains size zero. The SDK's volume wait methods poll the
volume get endpoint; there are no separate wait endpoints.

## Upstream integration

Set `LINODEGO_PATH` to a local [linodego checkout](https://github.com/linode/linodego/tree/main/test) and run the integration runner from the repository root:

```sh
LINODEGO_PATH=/path/to/linodego \
  ./testing/fakes/fakelinode/integration/run.sh
```

By default, the runner selects the tests defined in the checkout's
`test/integration/volumes_test.go`. Pass a Go test name pattern to select
different tests:

```sh
LINODEGO_PATH=/path/to/linodego \
  ./testing/fakes/fakelinode/integration/run.sh '^TestVolume_Create_smoke$'
```

The runner starts an adapter on an available loopback port, waits for it to be ready, and stops it afterward. It points linodego at the adapter, disables fixture mode, and supplies a dummy token; it does not use a real API token. It fails if no tests match. Some upstream tests include polling and sleeps, so they may be slow even with a local server. These tests exercise the linodego client, adapter, and fake together; individual upstream tests may make other network requests.

The runner uses the checkout's tests unchanged. For reproducible runs, use a checkout pinned to the desired upstream revision. However, the full upstream suite is not supported due to an expired-context bug in `TestVolume_WaitForLinodeID`. To run a passing `TestVolume_WaitForLinodeID`, use a checkout of this [fixed fork branch](https://github.com/bmendozaka/linodego/tree/volume-test-expired-ctx).
