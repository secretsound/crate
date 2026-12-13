# Backups, integrity and operations

Settings for everything below are under Admin → System, Admin → Import & export
and Admin → Logs.

## Encrypted backups

A backup is one streamed file (`crate-YYYYMMDD-HHMMSS.crbk`) holding a
consistent database snapshot (SQLite online backup; for Postgres Crate runs
`pg_dump`, which must be on the `PATH`, and says so if it is missing), the
settings, the secret key when it lives in the data folder and, optionally,
originals, archive PDFs and thumbnails. The archive is `tar.zst` or `tar.gz`,
cut into 64 KiB chunks and sealed with AES-256-GCM under a key derived from
your passphrase with Argon2id. Truncated, reordered or edited files fail to
open. The passphrase is stored sealed with Crate's secret key so scheduled
runs work. If you lose the passphrase, the backups cannot be read.

Targets: a folder (default `/data/backups`), S3-compatible storage, SFTP, or
any cloud account already connected under Sources. Choose daily, weekly,
monthly or a cron expression, and how many backups to keep. Home warns
administrators when there is no successful backup within twice the schedule
(or none at all), and a failed run emits the `backup.failed` event so
automations can notify you. "Verify" decrypts a stored backup and reads its
contents without restoring it.

```sh
crate backup --out crate.crbk          # asks for the passphrase (or CRATE_BACKUP_PASSPHRASE)
crate restore --in crate.crbk          # refuses to touch a non-empty data folder
crate restore --in crate.crbk --force  # replace it
```

On a brand-new instance the first setup screen offers "Restore from a backup
instead": upload the file, enter the passphrase, then sign in with your old
account.

## Layout of `/data` (restic and borg)

```
/data/crate.db            SQLite database (use the backup above, or stop Crate, before copying a live file)
/data/secret.key          encrypts stored secrets; keep it with the database
/data/originals/ab/<sha>  original files, named by SHA-256, never modified
/data/archive/<id>.pdf    searchable archive copies (can be regenerated)
/data/thumbnails/         previews (can be regenerated)
/data/export-mirror/      readable metadata, see below
/data/backups/            local backup target
/data/certs/              ACME certificates
/data/consume/            drop folder
```

`originals/` is append-only, so restic or borg deduplicate it well. Exclude
`thumbnails/` and `archive/` to save space. Point them at `/data/backups/` and
the `export-mirror/` folder, or back up the whole data folder while Crate is
stopped. With Postgres, back up the database separately (the `.crbk` already
contains a dump).

## Readable metadata (no lock-in)

When "Write metadata files" is on (the default), Crate keeps a small JSON file
per document in a separate tree:

```
/data/export-mirror/<folder path>/<original filename>.crate.json
/data/export-mirror/_unfiled/<original filename>.crate.json
```

Each file holds the title, dates, tags, sender and recipient, kind, entities,
custom fields, ASN, notes, source and the SHA-256 that names the original in
`originals/`. Only these small files are written, never a second copy of your
documents. They update a few seconds after any change, are reconciled daily,
and can be rebuilt on demand. Documents marked secret or sensitive are left
out.

## Integrity checks

Weekly by default (or on demand), Crate re-reads every original and archive
PDF and compares it with the stored SHA-256, reporting missing, changed and
unreadable files on Admin → System. Reads are throttled and pause while the
queue is busy. A failure emits the `integrity.failed` event (usable as an
automation trigger) and shows a warning on Home.

## Metrics and logs

`/metrics` (Prometheus format: documents, queue depth by state, job failures,
stored bytes, last backup and check times, Go runtime) is off until an
administrator enables it on Admin → System, and can require a bearer token.
Admin → Logs shows the last few thousand log lines from memory with level and
text filters, live follow and download.

## Reverse proxy and TLS

By default Crate trusts no forwarded headers. List your proxy's address or
CIDR range under Admin → System → Reverse proxy and `X-Forwarded-For`,
`-Proto` and `-Host` are honoured only for connections from it, which also
makes cookies `Secure` behind HTTPS. The page shows how the current request
arrived so you can check.

Forward-auth login (Authelia, Authentik, Caddy `forward_auth`) reads the user,
email and groups from headers you name, only from trusted proxies, and is off
by default. It can create member accounts automatically and promote members of
one group to administrator. OpenID Connect sign-in is separate; see
[Single sign-on](sso.md).

To let Crate terminate TLS itself, set `CRATE_ACME_DOMAIN` and
`CRATE_ACME_EMAIL`. Certificates are requested with HTTP-01 or TLS-ALPN-01
(ports 80 and 443 must reach Crate; override with `CRATE_ACME_HTTP_ADDR` /
`CRATE_ACME_HTTPS_ADDR`) and stored under `/data/certs`.
`CRATE_ACME_STAGING=true` uses Let's Encrypt's staging service.

## Update notice

Off by default. When an administrator turns it on, Crate asks the configured
release source (GitHub releases) once a day for the latest version and sends
nothing else. A badge appears on System and administrators can dismiss the
notice on Home. Crate never updates itself. Builds set the source with
`-ldflags "-X github.com/crate-docs/crate/internal/updates.ReleaseURL=https://github.com/OWNER/REPO/releases"`.
Forks can use `CRATE_UPDATE_URL`. With no source the feature is hidden.

## Memory budget

`CRATE_LOW_RESOURCE=true` is the preset for a Raspberry Pi or small NAS. Crate
runs one worker, one OCR job at a time, 240 px thumbnails instead of 400, no
automatic AI jobs, one heavy task (backup, integrity check, sidecar rebuild)
at a time, slower integrity reads (10 MB/s) with a short pause between files,
and lighter Argon2id settings for backups. Plan roughly 150–250 MB for Crate
itself while idle, plus 300–600 MB while OCR runs on a large scan. 1 GB of RAM
is workable, 2 GB comfortable. Admin → System shows resident memory (against
the container limit when there is one), CPU, queue, storage, database size and
free disk, read from `/proc`.
