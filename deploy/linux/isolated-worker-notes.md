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
and denial of caller-selected worker IDs. At that milestone there was no host-to-worker transport or selector integration. Keep the existing Motor and nginx configuration intact.

## Synthetic local transport and selector

Linux-only `internal/motorpreview` uses a private temporary directory (0700)
and Unix socket (0600) owned by the same OS user. The only accepted request
is a fixed read-only overview. The client checks ownership, file type, mode,
worker identity, HTTP status, response size and complete nonnegative typed
counts. No redirects, arbitrary routes, external connections or real data.

`ConfigureTestMotorSockets` is a trusted pre-start adapter. It rejects
duplicate configured socket paths and gives each registry reservation its own
read callback; the browser never supplies a path or worker ID. Misconfigured
identities return unavailable instead of another workspace's result. The
standalone `test-motor-worker` command accepts only a synthetic identity and
uses a fresh in-memory DB. It does not start the legacy Motor.

The existing SaaS selector requests the overview of each selected workspace
and displays it only if a test reader is assigned. It clears the previous
summary immediately on switching and logout, and ignores late responses,
including a stale 401. The browser integration test uses real temporary
registry and Motor DBs; the separate-process integration test exercises the
same authorized route across two Unix sockets.

The Unix socket mechanism is deliberately same-UID test transport, not
production-grade tenant isolation or process authentication. A malicious
process sharing the UID could impersonate another worker. Separate OS
identities, authenticated IPC, process lifecycle management, a complete
authorized panel and operational recovery still need verification. Do not
loosen the isolation template, modify nginx, or attach a real business.

To verify the isolated transport on a Linux host that supports Unix sockets,
from the `motor` directory run the following as a normal user (no service
changes, all data synthetic):
```sh
DS_REQUIRE_UNIX_SOCKET=1 go test ./internal/motorpreview ./internal/saasauth -run 'TestSeparateProcess|TestFixedEndpoint|TestMotorSocketRoutingAcrossProcesses|TestOverviewDecoding' -count=1 -v
```
The environment flag makes lack of socket support a failure rather than a
silent skip. The development environment blocked AF_UNIX; the actual
separate-process tests still have to pass on the target host.
