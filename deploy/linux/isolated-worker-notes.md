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
