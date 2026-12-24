# Website origins and visitor identity

This guide is for operators and website developers. It explains how website
origins are allowlisted and how visitor identity is verified; apply it before
embedding the widget on a site.

In Settings → Chat widget → **Allowed websites**, first add your website, one
per row, for example `example.com`. A missing scheme becomes `https://` (or
`http://` for `localhost` and loopback addresses) and any path is dropped.
`https://*.example.com` admits every subdomain of `example.com` over HTTPS on the
default port, but not `example.com` itself, so list both. Patterns must sit below
a domain you own; `*.com`, `*.co.uk`, and `*.github.io` are rejected. Add preview
and local development origins explicitly, including non-default ports. Copy the
installation snippet after saving.

When the workspace has a website, Helpin fills an empty list with that site
(without `www.`) and a pattern for its subdomains: when the installation is
created, and when the workspace website is saved. A saved list, including
**Allow any website or app**, is never changed. Otherwise the settings page shows
the same entries as a suggestion that an administrator saves.

An empty list denies all widget access, including existing session tokens.
Origin enforcement applies to HTTP and both WebSocket handshakes independently
of identity mode.
Static SDK assets and published help-center articles remain public.

New Community installations accept unsigned identities as **unverified visitor
claims** (`report_only`). Matching another visitor's email does not authorize
access to that visitor's conversations. An origin allowlist limits browser
embedding; it is not authentication for non-browser clients.

Enterprise keeps `enforced` for new installations. Both lazy creation and
workspace seeding write the edition mode explicitly. Existing installations
retain their saved mode. The column default in the current schema is
`report_only`; no upgrade migration changes an existing installation's saved
mode. Use the application setup path instead of inserting installations directly
into the database.

## Signed identities

Select **Require server-signed identities** only after integrating signing on
your application's server. Anonymous chat remains available. Identity requests
with missing, expired, or mismatched signatures are rejected in this mode.

### Generate and rotate credentials

Sign in again and complete two-factor authentication if enabled. Within 10 minutes,
open **Settings → Chat widget → Allowed websites** using a role with the
`support.admin` permission. Choose **Generate signing secret**. Save it directly
in your backend secret manager. The dialog closes after two minutes. You cannot
retrieve an existing secret. Only the public widget key belongs in the browser.

If your backend sends events, generate a separate **Server event key**. Send it
only in the `X-Auth-Token` header over HTTPS. On installations that still use
one key for both tasks, rotate the event key first and update the sender, then
rotate the signing secret and update your signer.

- **Rotate** keeps the current credential valid for 24 hours. Any earlier
  credential expires immediately. Update the backend and verify the new key
  before the deadline.
- **Replace immediately** invalidates previous versions of that credential.
  Replacing the signing secret also ends signed visitor sessions. If a shared
  key might have leaked, replace both credentials immediately.
- Regenerating the public widget key invalidates signed sessions and the old
  signing secret. Generate a new signing secret and update the embed and signer.

Capture normally refreshes its key list every 10 seconds. Allow for that delay
before switching a sender to a new event key. After immediate replacement,
buffer and retry events with the new key until capture accepts it.

An authenticated administrator can also send
`POST /api/support/inbox/installations/rotate-credential?workspace_id=WORKSPACE_ID`
with `{"kind":"signing","overlap":true}`. For an event key, use `"kind":"events"`.
The response includes the new `secret_key` once. Set `overlap` to `false` for
immediate replacement. Both fields are required. Keep the response out of logs.

Example server-side signing in Python (standard library only):

```python
import hashlib
import hmac
import time

def sign_identity(secret, widget_key, email, external_user_id="", company_id=""):
    issued_at = int(time.time())
    expires_at = issued_at + 300
    payload = "\n".join([
        "helpin-widget-identity:v1",
        widget_key,
        email.strip().lower(),
        external_user_id,
        company_id.strip(),
        str(issued_at),
        str(expires_at),
    ])
    return {
        "version": "v1",
        "issued_at": issued_at,
        "expires_at": expires_at,
        "signature": hmac.new(secret.encode(), payload.encode(), hashlib.sha256).hexdigest(),
    }
```

Attach the result as `identity_verification` to the identity payload. Sign the
same email, external user ID and company ID you submit. The secret is used as
its UTF-8 string, not hex-decoded. The maximum validity is 15 minutes; issue times
allow at most one minute of forward clock skew. Use HTTPS and keep clocks in sync.
Do not provide a signing endpoint that signs arbitrary visitor-supplied identities:
derive them from the logged-in user on your own backend.

Browsers omit `Origin` on same-origin GET requests (for example, a widget preview
on the dashboard host). Only this case may use the configured public widget
origin: the request host must match `PUBLIC_WIDGET_URL`, and browser-owned Fetch
Metadata must say `same-origin` with a `cors` or `same-origin` mode. The resolved
origin still must be explicitly allowed by the installation. Missing Origin
without these checks, navigation requests, cross-site requests, and WebSockets
without Origin are refused. This does not authenticate non-browser clients;
like Origin itself, Fetch Metadata can be forged outside a browser.
