# Users, spaces and roles

Every user has a family role (Admin → Users):

| Role | Can do |
| --- | --- |
| **Owner** (the setup user) | Everything, including admin pages, sources and settings |
| **Adult** | Full use of the archive, no admin pages |
| **Teen** | Sees and edits only documents they own, that sit in spaces they were added to, or that were shared with them. Never sees sensitive or secret documents |
| **Guest** | Read-only access to the folders, tags and documents shared with them, for a limited time (see Guests below) |

Existing administrators became owners and other users adults. The old admin
flag still works.

**Spaces** group documents with their folders, tags, kinds, senders, entities
and fields. Each person has a private Personal space, everyone shares
Household, and Admin → Spaces creates custom spaces (a business, a relative's
affairs) with viewer, editor or manager members. Pick the active space, or
"All spaces", from the switcher at the top of the sidebar (or the account menu
on a phone). The choice is remembered per user. Documents carry a space and an
owner. Every way documents arrive (upload, API, watched folder, email, cloud,
WebDAV, FTP, scanners, upload links) assigns an owner and a space: the
source's own setting under Sources, otherwise the uploader's choice, otherwise
Household. A space's ASN prefix (for example `BIZ-`) is a display label.
Numeric ASNs stay unique across all spaces.

**Sensitivity** is set per document (document page, bulk action, or a kind's
default): Normal, Sensitive (blurred thumbnail, a password or passkey check
within the last five minutes to open, preview or download, never sent to AI,
hidden from teens and guests) and Secret (the same, and hidden from search,
similar documents and the graph for everyone but its owner; notifications and
emails never carry its title or preview).

**Shared links** (`/s/<token>`, no sign-in) are created from a document, a
folder or a selection, with an expiry (1 hour to never), an optional password
(Argon2id), a download switch, a view limit and revocation. They are rate
limited, and sensitive or secret documents can only be shared after
re-confirming your password. Library → Shared links lists them with views and
expiry.

**Guests** (Admin → Guests) are advisers such as an accountant. Invite them by
email with an expiry and the folders, tags or documents they may read. They
sign in with a one-time magic link (`/g/<token>`). The link is shown for
copying when email is not configured. Every open and download writes an access
receipt and notifies you. Revoke at any time.

**Audit log** (Admin → Audit log, and the Activity tab of each document)
records views, downloads, shares, sensitivity and permission changes, sign-ins
and passkey changes with IP and browser, filterable and exportable as CSV.
Entries are kept 365 days by default. Change it on the same page.

**Passkeys** (Settings → Account) can be registered for passwordless sign-in
and for confirming access to sensitive documents. WebAuthn needs HTTPS or
`localhost`.

**Single sign-on** is OpenID Connect. See [Single sign-on](sso.md).

## How access is enforced

One `access.Viewer` travels in the request context and is turned into SQL
predicates on the indexed `documents.space_id`, `owner_id` and `sensitivity`
columns inside the same statement that lists, searches, counts or graphs
documents, so there is no per-row permission check and no N+1 queries. Search,
graph, chat and MCP retrieval, automations (they run with the rule owner's
permissions and never see sensitive documents), exports and the statistics all
use it. The model is documented at the top of `internal/access/access.go` and
tested by the authorization matrix in `internal/api/access_test.go`.

## Encryption at rest

Originals, archive PDFs and thumbnails are stored unencrypted on disk, so
protect `/data` with disk or volume encryption (LUKS, FileVault, encrypted
ZFS). Per-file encryption of sensitive documents is not built. The OCR text
that powers search lives in the database and would remain readable, while
encrypting it would disable search and snippets for those documents.
