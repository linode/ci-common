# Fake Linode API

`fakelinode` is an in-memory implementation of a subset of the linodego v3 client interface for tests. It is currently only used to test a subset of operations around volumes.

## List methods

All list methods support pagination in ID order: a positive page selects one page, while an unspecified page returns all results. The default page size is 100; explicitly supplied page sizes must be between 25 and 500. They update pagination metadata in the supplied options. JSON filters support equality and `+neq` on top-level scalar fields, and equality, `+neq`, and `+contains` for array membership. Multiple fields are combined with AND. Explicit `+eq` is also supported. Unsupported fields, operators, nested field paths, logical groups, numeric ranges, and custom ordering return a bad-request error, including when the result set is empty. Filtering is applied before pagination.

Supported filter fields are:

* Volumes: `id`, `label`, `status`, `region`, `size`, `linode_id`, `filesystem_path`, `tags`, `hardware_type`, `linode_label`, `io_ready`, `encryption`, and `locks`.
* Instances: `id`, `region`, `image`, `group`, `ipv4`, `ipv6`, `label`, `type`, `status`, `has_user_data`, `hypervisor`, `host_uuid`, `watchdog_enabled`, `tags`, `disk_encryption`, `lke_cluster_id`, `capabilities`, `interface_generation`, `maintenance_policy`, and `locks`.
* Instance disks: `id`, `label`, `status`, `size`, `filesystem`, and `disk_encryption`.
* Regions: `id`, `country`, `capabilities`, `status`, `label`, and `site_type`.

## Helper methods

* `Get` returns an isolated copy of a resource selected by its type and ID. IDs must be positive, or nonempty for regions; other input fields are ignored. A missing resource returns a Linode not-found error.

* `Inject` creates a `linodego.Instance`, volume, region, disk, or config and returns the resource with its fake-allocated ID. Supplied resource IDs must be zero (empty for regions). A disk or config requires `fakelinode.WithInstance(instanceID)` to associate it with an existing instance. The option cannot be repeated or used with other resource types. Instances and volumes receive a creation timestamp.

* `Mutate` modifies and returns an existing instance, volume, disk, or config, selected by resource type and ID. A mutation cannot change an ID or a creation timestamp, and does not change a child resource's owning instance. `Mutate` sets the instance or volume's `updated` field; disk and config update timestamps are controlled by the callback. Callbacks operate on an isolated copy, and a panic leaves the stored resource unchanged. Callbacks must not call methods on the same fake or retain their argument after returning.

* `Remove` deletes a resource using its type and ID. Removing an instance also removes its disks and configs and detaches its volumes. Removing a missing resource returns a Linode not-found error.

* `InjectFault` triggers an error for a matched API interaction. Fault rules are matched before resource lookup, so a retained rule can still affect calls for a removed ID. Faults are currently not removed when a resource is deleted.

Resource inputs and returned objects do not share nested state with the fake. Callers may change their own copies without changing stored resources.

`CloneVolume` reads its source and creates the detached clone in one locked transition.

## HTTP adapter

The adapter has no authentication and is intended for local tests only. State is shared by clients and reset when the process restarts. It seeds one region with Linodes and Block Storage Encryption capabilities; discover its fake-allocated ID through the region list endpoint. Handler operations that use multiple fake calls are not atomic: concurrent callers can observe intermediate states, and a failure can leave earlier steps committed. Faults after a fake operation's commit can likewise leave that operation committed even when the handler returns an error.

Supported v4 endpoints include region list and get; instance create, list, get, and delete; instance configuration create; instance disk and volume lists; and volume create, list, get, update, resize, clone, attach, detach, and delete. Unsupported endpoints return an error and are never forwarded to the real API. Event pollers are not implemented.

The fake validates volume sizes, labels, state transitions, attachment regions, configuration ownership, persistence, and attachment limits. It updates attachment metadata and configuration devices. Creation, cloning, resizing, and attachment complete asynchronously after a short simulated delay. When no configuration is specified, the fake selects the lowest-ID configuration; it does not track the last booted configuration. The SDK's volume wait methods poll the volume get endpoint.

## Upstream integration

Set `LINODEGO_PATH` to a local [linodego checkout](https://github.com/linode/linodego/tree/main/test) and run the integration runner from the repository root. By default, the runner selects the tests defined in the checkout's `test/integration/volumes_test.go`.

```sh
LINODEGO_PATH=/path/to/linodego \
  ./testing/fakes/fakelinode/integration/run.sh
```

Pass a Go test name pattern to select different tests:

```sh
LINODEGO_PATH=/path/to/linodego \
  ./testing/fakes/fakelinode/integration/run.sh '^TestVolume_Create_smoke$'
```

The runner starts an adapter on an available loopback port, waits for it to be ready, and stops it afterward. It points linodego at the adapter, disables fixture mode, and supplies a dummy token; it does not use a real API token. It fails if no tests match. Some upstream tests include polling and sleeps, so they may be slow even with a local server. These tests exercise the linodego client, adapter, and fake together; individual upstream tests may make other network requests.

The runner uses the checkout's tests unchanged. For reproducible runs, use a checkout pinned to the desired upstream revision. However, the full upstream suite is not supported due to an expired-context bug in `TestVolume_WaitForLinodeID`. To run a passing `TestVolume_WaitForLinodeID`, use a checkout of this [fixed fork branch](https://github.com/bmendozaka/linodego/tree/volume-test-expired-ctx).
