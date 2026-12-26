# Dropshia: private business teams (pilot)

Opt in only after the existing owner has successfully signed in with Google:
`bash deploy/linux/prepare-batched-release.sh --install-team https://your-origin`.
The installer tests/builds, uses one sudo, snapshots both stores and updates
the two services together. It preserves credentials, workspace and worker IDs.
No public registration, domain purchase, billing, or sending mode changes.

- Each invited Gmail signs in independently, accepts the invitation from
  their account and is bound to Google's verified subject. Invitations
  expire after seven days; no automated email is sent. If the OAuth project
  restricts access to test users, configure the invited account in Google
  Cloud as well.
- The owner can rename the workspace, cancel an invitation, remove a member,
  or transfer ownership to an already accepted member. Transfer requires the
  exact name confirmation and is atomic. By default the previous owner loses
  access; keeping them explicitly makes them a collaborator. Outstanding
  invitations are canceled at transfer. Other workspaces are untouched.
- The connected legacy panel grants collaborators full **operational** access
  (including business configurations and connections). Only the owner can
  manage the team. Other registry workspaces retain their existing read-only
  member policy. A collaborator does not gain access to another business.
  This is not a fine-grained permissions system.
- The original administrative token/cookie cannot authenticate the connected
  panel in team mode. The Motor checks the Google-backed SaaS session and
  current membership on each request, also on event stream delivery.
  Existing in-flight actions may finish; previously viewed data cannot be
  recalled. Root-only diagnostic reads still require the pre-existing bridge
  key. The key recovery flow does not authorize team changes or the connected
  operational panel; reauthenticate with Google.
- With a single connected business, Google sign-in opens its original panel.
  `/saas/?negocios=1` opens the management hub without automatic navigation.
  Use Mis negocios to return; the owner's Equipo y ajustes dialog contains
  the management actions. Other existing businesses keep their scoped panels.
- The legacy connection is still exactly one workspace, not automatic
  connected-worker provisioning for every newly created business.
- Do not downgrade to a build which predates team mode after inviting or
  transferring a business. Keep the protected registry snapshot for recovery.

After installation, sign in freshly from desktop and mobile, test an invited
account under the owner's explicit authorization, verify removal, and transfer
only after the intended recipient has accepted and confirmed access.
