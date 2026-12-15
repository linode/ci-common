# Fake Linode API

`fakelinode` is an in-memory implementation of a subset of the linodego v3 client interface for tests. It is not an HTTP server. The HTTP adapter and upstream integration described below are a plan, not implemented features.

Use `Inject` to add an instance, volume, `fakelinode.InstanceDisk` (including its parent `InstanceID`), or region. `Remove` removes a resource using its type and ID; other fields are ignored. Duplicate injections return an error, and removing a missing resource returns a Linode not-found error. Both leave fault rules unchanged. Fault rules are matched before resource lookup, so a retained rule can still affect calls for a removed ID.

Injected volumes are deep copied; instances, disks, and regions may share nested state with the caller, consistent with their read methods.

## Goal

Run a selected subset of the upstream [linodego integration tests](https://github.com/linode/linodego/tree/main/test/integration) against the fake, without changing the upstream test source. Requests would flow through the real linodego client, an HTTP adapter, and the fake. This tests the combined behavior, not just the fake's Go methods.

## Implementation plan

1. Implement an HTTP handler backed by one `API` instance. Start with the volume create, list, get, update, resize, and delete endpoints, plus region listing needed by the upstream volume test setup. Add other endpoints only when expanding the selected tests.
2. Translate requests and responses using the Linode API's paths, JSON, pagination envelopes, status codes, and error format. Volume timestamps need explicit wire serialization: the linodego `Volume` fields use `json:"-"` and cannot simply be marshaled as-is.
3. Inject test regions with the capabilities required by the selected tests and add region listing support. Preserve state across requests and clients within a test run; start with fresh state for each isolated run.
4. Close the behavioral gaps exposed by those tests. For example, volume creation currently sets `Created`, but not `Updated` or active status. Implement the needed defaults and transitions rather than returning canned success responses. Client-side wait methods poll HTTP endpoints; they are not separate API routes.
5. Add focused adapter tests for request decoding, response and error shapes, stateful operations, and missing resources. Run existing fake tests as well. Keep unsupported routes explicit and never forward them to the real API.

Start with `TestVolume_Create_smoke`, then expand to volume list, get, update, and resize tests. Tests involving instance creation, configuration, or attachment require additional fake behavior and endpoints. The full upstream suite covers many APIs outside the fake's current scope.

## Upstream integration plan

The upstream client reads `LINODE_URL`; the integration harness constructs clients using it. With an adapter listening locally, run a selected test from the upstream checkout's `test` directory:

```sh
env -u LINODE_FIXTURE_MODE \
  LINODE_URL=http://127.0.0.1:8080 \
  LINODE_TOKEN=dummy \
  go test ./integration -run '^TestVolume_Create_smoke$' -count=1
```

The token must be nonempty for upstream package initialization. Do not use a real token. Fixture playback must be disabled so requests reach the adapter; record mode is also unnecessary. Confirm requests reach the local adapter and fail closed rather than falling back to the real API. Some upstream tests include polling and sleeps, so they may be slow even with a local server.

Once the adapter exists, automate starting it, waiting for readiness, running the selected upstream tests against a pinned upstream revision, and stopping it. Report unsupported tests separately; do not treat a partial suite as full upstream compatibility.
