# Sources

Every document records how it arrived: `upload`, `consume`, `email`, `cloud`,
`webdav`, `ftp`, `filerequest` or `api`. Settings → Sources configures them.

- **Local folders** watch extra directories on the server, including volumes mounted into the container. See below.
- **Email** checks an IMAP mailbox. The wizard includes Gmail, Outlook, iCloud Mail, Fastmail and Yahoo. iCloud Mail is not iCloud Drive.
- **Cloud** syncs Google Drive, OneDrive, Dropbox, Box, pCloud, WebDAV, S3, SFTP or a folder on the server through rclone, which is compiled into the binary. Google Drive needs an OAuth client you create. The others can use a shared client. A Google Takeout zip can be uploaded from Sources or `POST /api/v1/sources/takeout`.
- **WebDAV** accepts scanner uploads at `/dav/inbox/` using an API token or the scanner password.
- **FTP** is off until you enable it. It is not encrypted. Prefer WebDAV when the scanner supports it.
- **Upload links** (`/u/<token>`) let someone send files without an account, with an optional password, expiry and file cap.
- **Barcodes** on a new scan can split it (a page that says `PATCHT` or `CRATE-SPLIT`), set the archive serial number, or store an EPC / Swiss QR payment. PDF detection needs `pdftoppm`. Without it the scan is still filed.
- **Network scanners** (AirScan / eSCL) are driven from the browser. See below.
- **Scan-to-folder printers** use SMB, FTP or WebDAV. See below.
- **Telegram** files photos and documents you send to a private bot. See below.
- **Web clipper** saves the page you are reading. See below.

## Local folders

Sources → Local folders watches any number of directories. Each one has a name, an absolute path, a check interval, and where new files should land (folder, tags, kind, sender, owner, space).

Inside a container the path is the path *in the container*, not the path on the host. Mount the host directory first, then add that mount:

```sh
podman run -v /mnt/nas/scans:/mnt/scans:Z ...
# then add /mnt/scans in Sources → Local folders
```

Docker accepts the same `-v` flag. **Check folder** reports a missing directory or a permissions problem before you save. Paths must be absolute. Crate refuses its own `originals`, `archive`, `thumbnails`, and `backups` directories. `/data/consume` and `/data/scans` are fine.

After a file is imported, the default is to move it into a `processed` subfolder, so a mounted share is not emptied. You can leave files in place or delete them instead. Files newer than a few seconds are skipped, so a copy that is still arriving is not grabbed. Subfolders can become Crate folders.

The consume directory from `CRATE_CONSUME_DIR` shows up as a built-in row named **Consume folder**. You can turn it off. Its path stays in the server configuration, and it still removes files after a successful import, which is how that folder has always worked. Extra folders you add record `source=folder`. The built-in one stays `source=consume`.

## Starter kinds and tags

A new install can start with a home set of kinds and tags (bills, receipts, tax, insurance, medical, and so on). The setup wizard checkbox **Start with common document kinds and tags** is on by default. An archive that already exists gets nothing until an administrator clicks **Add the starter set** on the Kinds page, the Tags page, or Admin → Data. That only adds names that are missing. It does not change a kind or tag you already have. ID document and Medical record start as sensitive. ID document and Mortgage / loan keep the paper original. Receipt is marked shred-ok.

## Network scanners (AirScan / eSCL)

Most scanners and multifunction printers made since about 2015 speak eSCL (Apple AirScan, Mopria Scan). Crate talks to them directly over HTTP and XML. No SANE, drivers or extra packages are needed. SANE-only scanners (USB or old network models) are out of scope. If one is all you have, use its scan-to-folder feature below.

1. Sources → Scanners → **Add scanner**. Enter the address, `http://host/eSCL` or `https://host:443/eSCL` (a bare host like `192.168.1.40` works too), and press Check to read what it can do. **Search the network** lists scanners that announce themselves over mDNS (`_uscan._tcp` and `_uscans._tcp`). That only works when Crate is on the same network segment as the scanner (use host networking in Docker) and is otherwise optional.
2. Add one or more **scan profiles**: flatbed or document feeder (ADF), duplex, resolution, colour / grey / black and white, PDF or JPEG, and where the result goes (folder, Kind, tags, entities). Only settings the scanner reports are offered.
3. **Scan** (Sources, or the Scan button in the top bar) runs a profile, shows progress, supports Cancel, and files the result through the normal pipeline as `source=scanner`, with the scanner's name as the detail. The feeder scans every sheet in the tray as one document.

Duplex on a feeder that cannot scan both sides in one pass is done in two rounds: Crate scans the fronts, asks you to flip the stack, scans the backs and interleaves the two (the same collation as the PDF tools: reverse-order backs are handled). Scanner addresses and profiles can be edited by administrators. Every signed-in user may scan.

## Scan-to-folder printers (SMB/FTP/WebDAV)

Older and office printers push files to a shared folder instead. Crate offers three targets and shows each one's host, port and user on Sources → Scanners → Scan to folder:

| Target | Where files go | Set up |
| --- | --- | --- |
| **SMB** (Windows share) | `consume/`, imported automatically | `docker compose -f docker/compose.yaml -f docker/compose.smb.yaml up -d` adds a Samba sidecar sharing `./data/consume` as `\\<host>\crate`. Set `SMB_USER` / `SMB_PASSWORD` first. |
| **FTP** | the scanner inbox | Sources → Scanners → FTP, enable and set the port. Not encrypted; trusted networks only. |
| **WebDAV** | the scanner inbox | `https://<host>/dav/inbox/`, user `scanner` plus the scanner password (or an API token). Best choice when the device supports it. |

Crate creates the consume folder group-writable with the setgid bit (mode 2775), so whichever user your share, FTP account or file manager writes as can drop files in. Files are picked up once they stop growing, so half-written scans are not imported. Set `CRATE_CONSUME_SUBDIRS_AS_FOLDERS=true` to turn sub-folders into Crate folders, so a scanner profile that saves to `Taxes/2025` files documents there.

Settings on common brands (menu names vary by model and firmware):

- **Brother**: Web Based Management → Scan → Scan to FTP/SFTP/Network/SharePoint → profile. For SMB (Scan to Network): host = Docker host, path `crate`, user = `SMB_USER`, password = `SMB_PASSWORD`. Leave the authentication method on Auto or NTLMv2. Pick PDF. Searchable PDF is not needed since Crate runs OCR.
- **HP** (Embedded Web Server): Scan → Scan to Network Folder → Add. Network path `\\<host>\crate`, the same credentials, file type PDF. On newer models enable SMB 2/3. Very old ones need SMBv1, which the Samba sidecar does not allow by default (see `docker/compose.smb.yaml`).
- **Canon** (Remote UI): Address Book → New → Destination type File (SMB). Host, path `crate`, user and password. "Use PASV mode" is for FTP only. For FTP enter the Crate host, port, user `scanner`, and path `/`.
- **Epson** (Web Config): Scan/Copy → Network Folder/FTP → Destination → add. Choose SMB (host, `crate`, user and password) or FTP (host, port, user, password). Epson asks for the folder as `\\<host>\crate`.
- **Xerox / Ricoh / Konica Minolta / Kyocera**: create an address book entry or scan template of type SMB, FTP or WebDAV (Kyocera: "SMB" or "FTP", Konica: "Scan to SMB"), with the host, share `crate` or the FTP/WebDAV path from the table, and the credentials.

If a printer cannot reach the share, check from another machine first (`smbclient //host/crate -U scanner`, or Windows Explorer), then check the firewall for port 445 (SMB), your FTP port, or the Crate port (WebDAV).

## Telegram bot

Send a photo or file to your own bot and it lands in Crate's inbox. Create a bot with @BotFather, paste its token under Sources → Chat bot, and add the Telegram user or chat IDs allowed to use it, each mapped to a Crate user (send `/start` to the bot to see your ID). Anyone else is ignored. Crate polls Telegram's `getUpdates` over HTTPS, so there is no inbound port, webhook or public URL to set up. The token is stored encrypted.

- Photos and documents are filed with `source=telegram`. The bot replies when processing finishes, with the document title.
- Photos sent within 20 seconds of each other become one multi-page document.
- `/start` greets and shows your ID, `/status` shows the queue, `/search <words>` returns the top three results with links. Commands are read-only.

Matrix and Signal are not supported.

## Web clipper

`extensions/clipper/` is a Manifest V3 browser extension for Chrome, Edge and Firefox (128 or newer) with no build step. It saves the page you are looking at as a single self-contained HTML file (stylesheets inlined, small images and fonts embedded, scripts removed) along with the address, title and any text you selected.

1. Create an API token with the **write** scope (API tokens).
2. Load the extension: Chrome/Edge `chrome://extensions` → Developer mode → Load unpacked → pick `extensions/clipper`. Firefox `about:debugging` → This Firefox → Load Temporary Add-on → pick `extensions/clipper/manifest.json`.
3. Open the extension's options, enter your Crate address and the token, and press Save and test. The browser asks for access to your Crate server only.
4. On any page, click the Crate button, choose a folder, tags and a note, and Save.

The extension posts to `POST /api/v1/clip` (write scope): `{url, html, title?, selection?, notes?, folderId?, tagIds?, tags?}`. Crate stores the snapshot as the original, produces a PDF when LibreOffice is available (otherwise from the page's text), records the address as the document's **Source** link, and files it with `source=clip`.

## Physical location, ASN labels and cover sheets

- **Location** is a free text field per document (for example `Box 3`), with a managed list for autocomplete (`/api/v1/locations`), a filter (`location:"Box 3"` in search, or the Location filter), and a bulk action ("Location and paper status").
- **ASN labels** (`/labels`): choose a range of archive numbers (`1-90, 120`) and a sheet (Avery 5160, Avery L7160, Avery L4731 or a plain list), skip positions on a part-used sheet, and print. The QR code encodes `…/asn/<n>`. Scanning it opens the document, and the barcode reader also uses it to assign the archive number to a scan. "Next free ASN" fills the range with unused numbers, and the setting "Assign the next ASN to new documents" numbers everything on arrival. Print with margins set to None and scale 100%.
- **Cover sheets** (`/cover-sheets`): a printable page whose QR code (`CRATE-COVER:<token>`) tells Crate that the pages after it belong in a chosen folder, Kind, tags, entities and location. Put it on top of the stack. The cover page is dropped and the settings apply until the next separator. A sheet can be reusable, one-time, or expire after a number of days.

## Retention and shred-safe

Organize → Retention sets, per Kind, how long to keep documents (counted from the document date or from when it was added) and what to do afterwards: move to Trash, flag for review, or only notify. Presets for the US, UK and Germany fill in common tax-record periods. They are general guidance, not legal advice. Check the rules that apply to you.

Each document also has a **paper** status: Shred OK, Keep original or Unknown, defaulting from its Kind (deeds and birth certificates default to Keep original). It shows as a badge and a filter.

A daily job applies the rules once an administrator turns it on, after a confirmation. It never deletes anything permanently: it moves documents to Trash (recoverable until you empty it), adds review flags, and sends one summary notification. The page shows a dry run of what would happen. Low-resource mode runs the job on a smaller batch. The `retention.due` event is available to automations.
