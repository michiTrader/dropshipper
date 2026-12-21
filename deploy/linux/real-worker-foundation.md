# Real Motor worker — guarded Linux foundation

This is a **separate, opt-in component**, not an installer or a multi-business
cutover. It creates a genuine Motor-schema SQLite database per designated
worker and serves aggregate dashboard counters only. No pilot database,
credentials or local WhatsApp session is imported by this code. It does not
replace the Vantora pilot, SaaS login, synthetic worker or existing Motor.
A guarded registry reservation and optional broker-reader configuration are
now implemented. See [real-worker-provisioning.md](real-worker-provisioning.md)
for the current preparation workflow. This does not enable any worker by default.

## Boundaries

- One service/identity and one `StateDirectory` per worker; dedicated
  systemd DynamicUser, owner-only state (0700), unique identity marker. Unknown
  nonempty state, unrecognized files, symlinks and hardlinked DB files are
  rejected. The marker is not proof of tenant ownership; provisioning must
  authorize and bind a workspace before allocating an identity.
- Systemd owns the Unix socket in `/run` (root:dropshipper-auth, 0660) and fd 3
  is inherited only by the matching worker. It opens no TCP listener.
- A separate high-entropy per-worker key is required for the one fixed GET
  operation, `/v1/overview`. No general purpose proxy, SQL, legacy API,
  settings, customer details, media, AI/WhatsApp send or webhook endpoints.
  The typed client validates the expected returned worker identity. The
  broker group must be restricted to the trusted broker identity; never add
  all workers to it. The broker, root, and host are trusted.
- Systemd reads the key as a service credential from a root-protected file;
  the key is not an environment variable, command argument, or log field.
  It is distinct from SaaS/panel credentials. Generate and rotate it only
  when provisioning a specific authorized worker.
- Full network denial, only AF_UNIX, no integrations initialized. Existing
  Vantora protection and behavior are unchanged.

## Supporting tests

From `motor/`, run `go test ./internal/realworker ./cmd/isolated-real-worker`
on Linux, and build `./cmd/isolated-real-worker` as a separate executable.
Run these with `DS_REQUIRE_UNIX_SOCKET=1` on a Linux host to ensure the Unix
transport test is not skipped by restricted executors. Tests cover actual Unix
transport, authentication, wrong worker identity,
fixed-route restrictions, separate Motor schema databases and unsafe state
rejection. These unit/integration tests do not emulate systemd's DynamicUser,
credential mounts or kernel sandbox. Those controls require validation on a
disposable Linux host before enabling even one instance.

## Future provisioning and operational work

An operator must create the dedicated credential file in
`/etc/dropshipper/worker-credentials/`, install the separately built binary in
`/opt/dropshipper-isolated/isolated-real-worker` as root (not writable by
worker/broker), and install the paired socket/service units. The identity may
contain only ASCII letters, digits, underscore or hyphen (1–64 chars) and
must be a stable, server-allocated opaque ID, not a business display name
or arbitrary string supplied by a browser. The registry now enforces a unique workspace-worker binding, and the
operator-only preparer verifies the reservation before creating a private
key. No production enable/start command is supplied.

Next work: actual per-business configuration, separate external connectors
and credentials, allowlisted egress, manual-message protections, queueing,
backup/restore, lifecycle/quota enforcement, migrations and recovery, and
authenticated UI routing. The new aggregate worker does not implement any of
those; it is deliberately not represented as a usable second live business.
