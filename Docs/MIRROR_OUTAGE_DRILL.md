# Native Lore mirror outage drill

Run this opt-in rehearsal from a VersionLab checkout with the Go version in
`go.mod` and the official, unchanged Lore tools pinned in `config/lore.version`:

```sh
VERSIONLAB_TEST_LORE=/absolute/path/to/lore \
VERSIONLAB_TEST_LORESERVER=/absolute/path/to/loreserver \
VERSIONLAB_TEST_MIRROR_OUTAGE=1 \
go test -timeout=4m -count=1 -v ./cmd/versionlab \
  -run '^TestAuthenticatedLoreSnapshotMirrorBoundary$'
```

The fixture runs two supervised local Lore/VersionLab instances with separate
TLS, credentials, databases and volumes. The instances and operator-managed
peer are generated on loopback; there is no real repository, service URL,
credential or volume argument. Allow about two minutes: the retry genuinely
waits on the worker timer, not a mocked clock.

After the existing native access and two-way mirror assertions, the drill:

1. Records the settled baseline and destination tip, stops the destination,
   confirms its native listener is unavailable and pushes a distinct,
   binary fixture file to the still-running source.
2. Requests one sync. The job and repository settings API report
   `mirror_setup_failed` (the unreachable endpoint cannot open its native
   probe). The existing common checkpoint and source pin are unchanged, the
   lease is released, and the first failure schedules a 60-second backoff.
3. Restarts only the destination using the same volumes and native identity,
   checks that its original signing key and native transport CA are unchanged,
   verifies its previous tip with the original client session, and waits for
   the unchanged source worker to retry on its own. There is no second manual run, edited schedule or forced
   overwrite. The fixture checks that the job returns to its normal cadence,
   the original destination tip is the exact parent of the imported revision,
   and both old and new pins still return their expected bytes.

These checks cover loss of a TLS-native peer before transfer and recovery with
its identity and storage intact. They do not cover a mid-publish outage, disk
loss, TLS identity change, or Git/LFS remote outage. Never run an outage
rehearsal by disabling a production peer. When restoring an operator
deployment to the same identity, keep its configured signing key and
native transport certificate/CA storage as well as its SQL and Lore data;
replacing them is outside the scope of a routine restart.
