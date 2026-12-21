# Isolated Motor test workers (template only)

This is a future local pilot template, not a deployment or tenant router. Use
synthetic data only. Prepare a root-owned, non-writable Motor executable at
`/opt/dropshipper-isolated/motor` and a shared, root-owned, non-writable test
knowledge tree at `/opt/dropshipper-isolated/knowledge`. Do not place secrets,
a `.env`, real business files, or customer data in either location. Motor's
working directory and database are per-instance state, not the shared tree.

For each simple, distinct instance identifier, provision its required
`/etc/dropshipper/isolated-INSTANCE.env` from the example, root-owned mode
`0600`, with a unique numeric `PORT` between 1024 and 65535. Missing files or
invalid ports cause startup to fail. Port uniqueness is an operator obligation;
the unit does not check other instances. Do not add credentials or external
service configuration. The process receives only the explicitly constructed
environment. State directories use distinct dynamic identities and mode 0700;
do not share or reuse state between businesses.

`PrivateNetwork=yes` gives each worker its own network namespace, so its
`127.0.0.1` listener is not accessible from the host's loopback. There is no
public ingress, host access path, proxy, or routing configuration in this
example. The IP policy permits loopback within the namespace and denies other
IP traffic; the private namespace is also required. Verify these protections
on the target host before using any test worker. Unix-domain sockets are not
covered by the IP policy; host filesystem and socket access still matter.

Motor itself contains default external-service URLs and may persist settings in
its database. The template does not remove those defaults or enforce that the
application never stores credentials. Start with fresh test-only state and keep
external services disabled. Network isolation is essential; do not treat this
as production-grade tenant isolation or run real businesses on it. A reused
instance state directory can retain earlier settings, even after its env file
changes. Dynamic identities and systemd sandbox features depend on the host;
review their actual behavior and isolation before any pilot.

## Workspace routing milestone

Registry schema v10 reserves an opaque, unique test-worker ID for each
workspace through the internal trusted `ReserveTestMotor` method. Reserving
an existing workspace again returns its existing ID, including after a
registry restart. No browser endpoint can create, redirect, or reassign this
binding. No host names, ports, paths or credentials are persisted in it.

`GET /api/workspaces/{id}/motor/overview` validates the current SaaS session
and resolves membership plus binding in a single database query. A caller
cannot pass a worker ID or arbitrary path/query through it. Unassigned
workspaces return `sin_asignar`; a reservation without a trusted reader
returns 503, not a fallback to another business. A configured test reader
returns only four counts from a single SQLite read snapshot.

The production command does not register readers or reserve workers. The
test exercises two independent Motor database files, restart persistence,
session revocation, cross-account isolation, switching within one account,
and denial of caller-selected worker IDs. There is currently no host-to-worker
transport, live process registry, browser selector integration, or full
legacy panel routing. Keep the existing Motor and nginx configuration intact.
A later transport must authenticate worker identity and preserve the private
network namespace; do not use arbitrary reverse proxies or loosen isolation
to make this endpoint reachable.
