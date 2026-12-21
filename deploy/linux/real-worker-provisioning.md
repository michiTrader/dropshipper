# Real Motor — opt-in broker and local reservation

This is the next step after the guarded aggregate worker foundation. It
connects **only a read-only overview**, not a new functional sales backend.
Nothing in an ordinary pilot release installs or starts this worker. Existing
Motor, its data, private bridge, WhatsApp and IA configuration remain separate.

## Local administrative workflow (future isolated-host validation)

1. Build `motor/cmd/isolated-real-worker` separately and verify the binary.
   For systemd validation, it must be root-owned, not writable by the broker
   or service, at the path in the paired worker service unit.
2. A trusted operator uses the new binary's `reserve <owner-id> <workspace-id>`
   subcommand as the non-root `dropshipper-auth` service identity. The command
   operates only on the existing dedicated SaaS registry at
   `/var/lib/dropshipper-auth/registry.db`, not an arbitrary file or legacy
   Motor database. The operator must explicitly set the nonsecret
   `SAAS_LEGACY_WORKSPACE` to the exact legacy workspace ID (or `none` only
   on a host without any legacy bridge), to prevent accidentally reserving
   the legacy workspace. An owner membership is mandatory. It returns a
   stable opaque worker ID; the command does not start a process or import data.
3. Root calls the binary's `prepare-key <worker-id>` for the returned
   reservation. It checks the binding by re-executing the binary with the
   broker UID/GID and a clean environment, never opening the registry as
   root. On successful authorization, it atomically creates a unique
   credential at
   `/etc/dropshipper/worker-credentials/<worker-id>.key`, or leaves the existing
   valid credential unchanged. The expected permissions are root-owned
   parent with no group/other write, root:dropshipper-auth 0750 credential
   directory and root:dropshipper-auth 0640 regular single-link key file.
   The key is not printed, passed in arguments, or duplicated.
4. The systemd worker template consumes this key with `LoadCredential`; the
   SaaS process can read it under the broker group using a validated
   startup-only loader. Explicit `SAAS_REAL_WORKERS` in the trusted SaaS
   service configuration accepts a comma-separated list of reserved worker
   IDs, at most 64, with no duplicates or empty entries. It is rejected if
   synthetic mode is configured. There is no new network access and no
   process startup from loading this configuration.
5. Validate the existing systemd DynamicUser, private state, credentials,
   and Unix IPC socket on a separate disposable host before any deployment.
   The SaaS router resolves access from its registry for each owner request,
   not from any browser-supplied worker ID. Missing readers or unavailable
   workers do not fall back to another tenant. A legacy bridge keeps its
   existing behavior.

Only the reservation, credential creation and broker reader plumbing are
implemented here. Ordinary business creation still does **not** create or
activate a real worker. There are no service enable/start instructions in
this document, nor is production activation implied by configuration.
Adding a reader requires a later broker restart under operator control; the
existing pilot installer never opts in.

## Verification

Run from the motor module:

```
go test ./cmd/isolated-real-worker ./cmd/saas-auth ./internal/tenancy ./internal/realworker
```

These tests verify persistent separate reservations, rejection of missing
owners and legacy workspace reservation, credential creation/idempotence,
unsafe file and directory rejection, and refusal of unreserved/duplicate
workers and shared keys. The operator UID-drop path and actual systemd
installation need host validation. Run the Unix socket suite with
`DS_REQUIRE_UNIX_SOCKET=1` on Linux before activating this component.

Further work required: per-worker full authenticated Motor API, per-business
settings and connector credentials, migration/backup, routing, lifecycle
policy, allowlisted network access, and real integration testing.
