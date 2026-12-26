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
standalone `test-motor-worker` command accepts a synthetic identity and
uses a fresh in-memory DB by default. It does not start the legacy Motor.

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
silent skip. The development environment blocked AF_UNIX; the user confirmed all four transport tests passed on the target VPS.


## Managed synthetic lifecycle and persistent test state

The trusted Linux Supervisor starts only the configured executable with a
fixed set of arguments, stripped environment, bounded startup, worker ID
validation, a limit of eight active synthetic workers, explicit stop and
shutdown, and retry backoff after unexpected termination. Workers exit if the
supervisor's input pipe closes. No web endpoint configures the executable,
state path or worker ID; ConfigureTestMotorSupervisor maps only explicitly
reserved test IDs. The production saas-auth command still does not call it.

A new synthetic state root can only be created as a fresh private directory
by the test harness. Each worker uses a private directory named with its
opaque ID, exact identity marker, exclusive file lock, and its own SQLite
database. Existing unmarked roots, unexpected files, wrong identities,
symlinks, shared or nonprivate state files, and a second opener are rejected.
The test launcher does not accept a database path or import real data.
A crash during first creation may leave an incomplete state directory which
is intentionally rejected; investigate rather than repurposing it.

The local state tests cover restart persistence, distinct messages with
identical contact IDs, and rejection of unsafe state. Actual child process
recovery tests require Unix sockets on the target host and build the
synthetic executable from this checkout. From motor, run:

```sh
DS_REQUIRE_UNIX_SOCKET=1 go test ./internal/motorpreview ./internal/saasauth -run 'TestSyntheticState|TestSupervisor|TestManagedMotorRecovery' -count=1 -v
```

No service installation, network exposure, real records, or production
routing is involved. The tests exercise explicit stop, process loss and
restart, separate persistent data, registry reopen and membership checks.
The test supervisor is still a same-UID prototype and serializes access;
it is not a production OS isolation boundary or production worker pool. A
killed worker can leave its private socket directory until separately cleaned.
The original panel has absolute API and media paths; it must not be blindly
reverse proxied under a dynamic workspace. Production needs an authenticated
IPC boundary between separate identities, scoped legacy routes and asset
handling, external-side-effect guards, recovery and capacity verification.

## Scoped read-only original-style panel

The synthetic worker now exposes a second fixed typed endpoint for a bounded
snapshot of products, simulated contacts, recent messages, and simulated
orders. The store reads one transaction; phone numbers are not returned,
contacts use snapshot-local numeric references, and raw product JSON, payment
fields, media paths, and real contact rows are not returned. The worker returns
only typed JSON. The supervisor checks the expected worker ID as before and
does not forward arbitrary routes.

The SaaS selector exposes an "Abrir Motor de pruebas" action only when the
trusted supervisor has registered a panel reader. The page is scoped to
/saas/motor/{workspace}/, with membership checked for the page, assets, fonts
and data. It uses the original Motor's CSS, logo and font assets with relative
paths under the workspace and a separate read-only renderer. There is no
root-level legacy JS, token storage, service worker, or writable API under the
scope. The browser clears content on page hide and rechecks the session on
return. The four original-style views are Inicio, Productos, Conversaciones,
and Pedidos. This is not the full operational legacy panel; no integrations,
messages, order actions, payment or external services are enabled.

The original Motor's static asset embed now excludes Go sources; its existing
root routes and assets are otherwise unchanged. The synthetic panel is not
registered by the production command, and it is not deployed. Tests cover
membership on every asset, denied unknown routes and methods, scoped queries,
two separate DB fixtures, DOM selection and escaping, and existing panel
regressions. The target Unix socket integration test now also exercises
snapshot routing to the supervised processes and recovery.

Run as a normal user from motor; no systemd changes:
```sh
go test ./internal/store ./internal/saasauth ./internal/api -run 'TestSyntheticPanelSnapshot|TestScopedMotorPanel|TestCloudPanel|TestPanelServesWithoutEmojiShell' -count=1 -v
DS_REQUIRE_UNIX_SOCKET=1 go test ./internal/saasauth -run '^TestManagedMotorRecovery$' -count=1 -v
```

## Opt-in private pilot deployment

The administrator may now opt in to the read-only synthetic panel through
`SAAS_SYNTHETIC_WORKSPACES`, an explicit comma-separated list of at most eight
workspace IDs owned by the private pilot. Google mode or external WhatsApp
configuration cannot be combined with this mode. The server reserves worker
IDs only for validated pilot-owned workspaces. It runs the fixed installed
`/opt/dropshipper-auth/test-motor-worker` executable with a scrubbed environment
and lazily opens an empty in-memory database per selected business. No real
Motor data is imported. Restarting discards this scratch state; durable
synthetic state remains covered by the separate supervisor tests.

Build both executables and use `install-private-preview.sh` on the VPS from a
terminal. It prompts for explicit test-business selection, backs up the private
registry and binary while stopped, installs the two executables, restricts
the SaaS unit to loopback and hides the existing legacy Motor directories.
It verifies service and HTTPS status and rolls back on failure. Sign in again
after restart and choose "Abrir Motor de pruebas" in the selected business.
Verify the authenticated page in the browser; the installation checks alone
do not test the lazy worker IPC.

This is a trusted-code private pilot, not a tenant security boundary: workers
still share the SaaS process UID. No live integrations, writes, customer data
or production multi-tenant workers are authorized by this opt-in.

## Automatic private-pilot provisioning

When the administrator additionally opts in with `SAAS_SYNTHETIC_AUTO=1`,
new businesses created in the private pilot receive a unique synthetic
worker reservation in the same SQLite transaction as their workspace and
owner membership. Capacity is limited to eight reservations; the ninth
creation is rejected without creating an incomplete business. Previously
reserved pilot businesses remain discoverable after restart; existing
unreserved businesses and the legacy Motor are not changed. The worker is
still read-only, in-memory, and lazily started, under the same service UID.
No real data or integrations are enabled.

The upgrade script recognizes the exact previously generated drop-in,
retains its selection without prompting again, adds the automatic option,
and restores the earlier drop-in on a failed upgrade. It refuses custom
drop-ins. A first installation still prompts for explicit test selection.

## Existing real Motor: single-owner bridge

The existing restored Motor at loopback:18080 can be assigned to exactly one
workspace owned by the private pilot. This is different from a per-tenant
Motor: it opens the original root panel, with its existing records and
existing routes, through an independent Motor session. The SaaS verifies
session, membership, configured workspace and Origin before calling a fixed
local endpoint using a dedicated random shared key. It forwards only the
Motor's Secure, HttpOnly, SameSite=Strict session cookie. No administrator
token is copied into the SaaS service or browser JavaScript, no customer
records are proxied, and no browser supplies a backend address or key.
The Motor endpoint refuses unconfigured, non-loopback, forwarded, missing
or incorrect-key requests. The existing native login is preserved.
SaaS logout clears the Motor cookie in that browser; the original Motor's
session validity and token rotation semantics are otherwise unchanged.

`install-real-pilot-bridge.sh` selects an exact existing pilot-owned
workspace by administrator-provided name, backs up both private data
directories and binaries, installs a shared root-only environment file,
disables synthetic workers in the account service, verifies both services,
tests an authenticated read of the real Motor contacts endpoint without
printing any data, and verifies public unauthenticated API restrictions.
It leaves the Motor's external network restriction unchanged. On error it
restores binaries and removes the new drop-ins; existing database contents
are never overwritten by rollback. No real WhatsApp, AI, Dropi or payment
connection is started by this deployment. Do not interpret this bridge as
a general multi-tenant implementation; new real business workers need an
independent OS identity, separate storage and authenticated routing.

## Connected single-owner pilot — explicit manual assistance

After the real bridge is installed, `enable-real-pilot-manual.sh` can install
a Motor with `CLOUD_MANUAL_ASSISTED=1` and allow public outbound connections
while retaining a loopback listener and denying private/link-local destination
ranges at the systemd unit. Actual connectivity and enforcement depend on the
host resolver and kernel/cgroup support; the installer reports the effective
configuration and checks the runtime manual guard, not third-party credentials.
It refuses automatic approvals, automatic follow-up or an active ngrok tunnel
in the saved settings before making any changes. It backs up files while the
Motor is stopped, and restores the previous binary and network drop-in on failure.

## Connected single-owner pilot — automatic replies by default

`enable-real-pilot-auto.sh` installs a Motor with `CLOUD_MANUAL_ASSISTED=0` and
leaves the reply mode to the panel: `negocio.conversacion.modo_manual_asistido`
is off by default, so the AI answers real inbound messages. The owner switches
between automatic and manual-assisted replies in Ajustes; the change applies
immediately, without restarting, and switching to automatic hands the paused
real chats back to the AI. The startup guard still wins: while a unit runs with
`CLOUD_MANUAL_ASSISTED=1` the panel cannot select automatic replies. Manual
assistance keeps refusing automatic approvals and automatic follow-up, so orders
still wait for the owner. The installer backs up the previous binary and
drop-in, verifies through the authenticated API that the server guard is off and
that the AI and WhatsApp can answer, and restores the previous state if any
check fails. `install-batched-release.sh` and `enable-whatsapp-cloud.sh` accept
either explicit mode and verify the one the unit actually runs.

Manual assistance is enforced at engine, sales, and API boundaries: real inbound
messages are saved without scheduling an answer; pending replies and automatic
follow-ups are not resumed; the owner cannot resume automatic real chat replies;
automatic approval is refused regardless of saved configuration. System-generated
customer notices become panel alerts rather than outgoing messages; owner
notifications remain in-panel except an explicitly requested test. A user can
request an AI draft and send it only after reviewing it; manual text, attachments
and explicitly approved order operations remain available. Simulator chats may
still use the simulator's AI. No service is configured with credentials by the
installer. The account service stays unchanged. This remains one private
business, not a shared production multi-tenant Motor.
