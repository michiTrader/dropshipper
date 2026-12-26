# Private Google sign-in for the existing Motor pilot

This is not public registration. The existing owner, memberships, workspace IDs,
legacy bridge, chats, catalogs, orders and connection settings remain as they were.
The pilot accepts one explicitly configured Gmail address, then pins the Google
subject (sub) on the first verified login. It refuses a subject already bound
to another user, or a different subject using the same address. No account merge
by email is performed.

## One-time operator setup (after installing this release)

1. In Google Cloud, create an OAuth web application for Dropshipper. Configure
   the Google Auth consent screen for the private test and authorize the Gmail
   account that owns the existing private pilot. Use only the basic identity
   scopes: openid, email, profile. In the OAuth web client's authorized redirect
   URIs, add the exact HTTPS public origin plus /auth/google/callback. Use the
   actual public origin configured on the VPS. Google may require an approved
   domain or an alternative public origin; do not weaken verification or change
   the existing service origin without checking the reverse proxy.
2. On the VPS, from the verified release checkout, run bash deploy/linux/prepare-google-release.sh as the normal administrator account. This tests and builds the authorization binary, then performs a single sudo invocation. If the compatible binary is already installed, sudo bash deploy/linux/configure-private-google.sh is sufficient.
   Enter the Gmail address, client ID and client secret directly in the terminal.
   The script saves a root-only backup, preserves existing credentials and
   settings, backs up the stopped SaaS registry and previous binary for the combined update, restarts only the SaaS authorization service, checks the new mode through the public HTTPS route
   and rolls back on startup failure. Do not share secrets in chat or commit them.
3. Open /saas/ in the regular browser (not an embedded webview), select
   "Continuar con Google", and open the same existing business. Test another
   device: it should show that business with an independent session. Closing
   one session must not close the other. The private recovery key remains
   available behind a secondary button if Google fails.
4. Optional: after Google works on both devices, run the same script with
   --google-only. This disables SaaS private-key login and revokes old SaaS
   sessions; use Google again. A separate administrative Motor recovery key
   remains for server operation, not routine login. Do not rotate it per device.

Unchanged private Google policy survives a routine service restart. A change
to the owner email, pilot key digest, or recovery mode revokes existing SaaS
sessions. Previously linked Google subject cannot be silently replaced; account
recovery/transfer needs explicit operator handling. Sessions expire after 24h.
No token is copied to another device. Existing normal Google-only mode (without
private pilot) remains separate, and cannot acquire the private pilot account.

Actual Google authentication and the VPS reverse proxy must still be tested
after installing the release and configuring the OAuth client. Local HTTP tests
use a mock provider and do not create credentials or contact Google.
