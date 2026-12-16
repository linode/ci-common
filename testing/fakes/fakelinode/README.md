# Fake Linode API

`fakelinode` is an in-memory implementation of a subset of the linodego v3 client interface for tests. It is currently only used to test a subset of operations around volumes.

All list methods support pagination in ID order: a positive page selects one
page, while an unspecified page returns all results. The default page size is
100, with a maximum of 500. They update pagination metadata in the supplied
options. A nonempty filter returns an error because filtering is not implemented.

## Helper methods

* `Inject` adds an instance, volume, `fakelinode.InstanceDisk` (including its parent `InstanceID`), or region. Duplicate injections return an error. The injected resource will have its `created` field set.

* `Mutate` modifies and returns an instance, volume, or `fakelinode.InstanceDisk`. The modified resource will have its `updated` field set. Returned volumes do not share nested state with the fake; instances and disks may.

* `Remove` deletes a resource using its type and ID. Removing a missing resource returns a Linode not-found error.

* `InjectFault` triggers an error for a matched API interaction. Fault rules are matched before resource lookup, so a retained rule can still affect calls for a removed ID. Faults are currently not removed when a resource is deleted.

## HTTP adapter

The adapter has no authentication and is intended for local tests only. State is shared by clients and reset when the process restarts. It seeds one region, `us-test`, with Linodes and Block Storage Encryption capabilities.

Supported v4 endpoints are region list and get, and volume create, list, get, update, resize, and delete. List pagination is supported, but filtering is not. Unsupported endpoints return an error and are never forwarded to the real API. The fake creates volumes immediately active; it does not model all API defaults, validation, or asynchronous behavior. In particular, a volume created with no size retains size zero.

## Upstream integration

Set `LINODEGO_PATH` to a local [linodego checkout](https://github.com/linode/linodego/tree/main/test) and pass a Go test name pattern to the runner:

```sh
LINODEGO_PATH=/path/to/linodego \
  ./testing/fakes/fakelinode/integration/run.sh '^TestVolume_Create_smoke$'
```

The runner starts an adapter on an available loopback port, waits for it to be ready, and stops it afterward. It points linodego at the adapter, disables fixture mode, and supplies a dummy token; it does not use a real API token. It fails if no tests match. Some upstream tests include polling and sleeps, so they may be slow even with a local server. These tests exercise the linodego client, adapter, and fake together; individual upstream tests may make other network requests.

The create smoke, encrypted create, list, get, update, and resize tests have been exercised against the adapter. Tests involving instances, configuration, or attachment need additional endpoints and fake behavior; the full upstream suite is not supported. For reproducible runs, use a checkout pinned to the desired upstream revision.
