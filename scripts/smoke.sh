#!/usr/bin/env bash
# Smoke test for a built Crate container image.
#
#   scripts/smoke.sh [IMAGE]            (default: crate:dev)
#
# It starts the image, waits for /healthz, runs first-run setup through the
# API, uploads a scanned-looking (image only) PDF and checks that OCR turned
# it into searchable text, then verifies a few hardening basics. The container
# and its data directory are removed afterwards, pass or fail.
#
# Environment:
#   ENGINE        podman or docker (default: podman if installed, else docker)
#   SMOKE_PORT    host port to publish (default 18080)
#   SMOKE_NAME    container name (default crate-smoke)
#   SMOKE_DATA    host data directory (default ~/.cache/crate-smoke-data)
#   SMOKE_KEEP    set to 1 to leave the container and data in place
#   SMOKE_RUN_ARGS extra arguments for `run`, e.g. "--userns=keep-id -e PUID=0"
#   SMOKE_TIMEOUT seconds to wait for OCR (default 240)
set -euo pipefail

IMAGE="${1:-${IMAGE:-crate:dev}}"
ENGINE="${ENGINE:-$(command -v podman >/dev/null 2>&1 && echo podman || echo docker)}"
PORT="${SMOKE_PORT:-18080}"
NAME="${SMOKE_NAME:-crate-smoke}"
DATA="${SMOKE_DATA:-$HOME/.cache/crate-smoke-data}"
TIMEOUT="${SMOKE_TIMEOUT:-240}"
BASE="http://127.0.0.1:${PORT}"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/crate-smoke.XXXXXX")"
JAR="$WORK/cookies"

pass=0
fail=0
ok()   { pass=$((pass + 1)); printf '  ok    %s\n' "$*"; }
bad()  { fail=$((fail + 1)); printf '  FAIL  %s\n' "$*" >&2; }
check() { # check "description" command...
	local what="$1"
	shift
	if "$@" >/dev/null 2>&1; then ok "$what"; else bad "$what"; fi
}

cleanup() {
	local code=$?
	if [ "${SMOKE_KEEP:-0}" != "1" ]; then
		if [ "$code" -ne 0 ] || [ "$fail" -ne 0 ]; then
			echo "--- container log (last 40 lines) ---" >&2
			"$ENGINE" logs --tail 40 "$NAME" >&2 2>&1 || true
		fi
		"$ENGINE" rm -f "$NAME" >/dev/null 2>&1 || true
		# Rootless podman may map the files to a sub-uid; remove them from inside that namespace.
		if [ "$ENGINE" = "podman" ]; then
			podman unshare rm -rf "$DATA" >/dev/null 2>&1 || true
		fi
		rm -rf "$DATA" 2>/dev/null || true
	fi
	rm -rf "$WORK"
	exit "$code"
}
trap cleanup EXIT

api() { # api METHOD PATH [curl args...]
	local method="$1" path="$2"
	shift 2
	curl -fsS -X "$method" -b "$JAR" -c "$JAR" -H 'X-Requested-With: crate' "$BASE/api/v1$path" "$@"
}

json_field() { # json_field FIELD  (reads stdin; simple top-level string/number/bool field)
	sed -n "s/.*\"$1\":\"\{0,1\}\([^\",}]*\)\"\{0,1\}.*/\1/p" | head -n1
}

echo "Crate smoke test: $IMAGE via $ENGINE on port $PORT"

"$ENGINE" rm -f "$NAME" >/dev/null 2>&1 || true
if [ "$ENGINE" = "podman" ]; then podman unshare rm -rf "$DATA" >/dev/null 2>&1 || true; fi
rm -rf "$DATA"
mkdir -p "$DATA"

# :Z relabels the directory for SELinux (Fedora, RHEL); harmless elsewhere.
# shellcheck disable=SC2086
"$ENGINE" run -d --name "$NAME" -p "${PORT}:8080" -v "$DATA:/data:Z" ${SMOKE_RUN_ARGS:-} "$IMAGE" >/dev/null

echo "waiting for /healthz"
for _ in $(seq 1 90); do
	if curl -fsS "$BASE/healthz" >/dev/null 2>&1; then break; fi
	sleep 1
done
check "healthz answers ok" curl -fsS "$BASE/healthz"
check "setup is offered on a fresh install" sh -c "curl -fsS '$BASE/api/v1/setup/status' | grep -q '\"needsSetup\":true'"

api POST /setup -H 'Content-Type: application/json' \
	-d '{"username":"smoke","password":"smoke-test-password","displayName":"Smoke"}' >/dev/null && ok "first-run setup creates the owner" || bad "first-run setup"
check "signed in after setup" api GET /auth/me
check "/metrics is disabled by default" sh -c "[ \"\$(curl -s -o /dev/null -w '%{http_code}' '$BASE/metrics')\" = 404 ]"
check "SSO providers endpoint answers" sh -c "curl -fsS '$BASE/api/v1/auth/providers' | grep -q '\"password\":true'"

# A scanned-looking PDF: text drawn as pixels only, so a text layer must come from OCR.
"$ENGINE" exec "$NAME" sh -c 'printf "%s\n" "/Helvetica findfont 40 scalefont setfont 72 700 moveto (Invoice number 4711 from Crate smoke test) show 72 640 moveto (Total amount due 123 euro) show showpage" \
	| gs -q -dBATCH -dNOPAUSE -sDEVICE=pdfimage24 -r200 -sOutputFile=/tmp/smoke.pdf - && cat /tmp/smoke.pdf' >"$WORK/smoke.pdf"
[ -s "$WORK/smoke.pdf" ] && ok "generated an image-only sample PDF ($(wc -c <"$WORK/smoke.pdf") bytes)" || bad "generate sample PDF"
if [ "$(pdftotext "$WORK/smoke.pdf" - 2>/dev/null | tr -d '[:space:]' | wc -c)" -gt 0 ] 2>/dev/null; then bad "sample PDF unexpectedly has a text layer"; fi

up=$(api POST /documents -F "file=@$WORK/smoke.pdf;type=application/pdf") || { bad "upload failed"; exit 1; }
id=$(printf '%s' "$up" | sed -n 's/.*"id":"\([^"]*\)".*/\1/p' | head -n1)
[ -n "$id" ] && ok "uploaded document $id" || { bad "upload returned no id: $up"; exit 1; }

echo "waiting for processing (up to ${TIMEOUT}s)"
status=""
for _ in $(seq 1 "$TIMEOUT"); do
	status=$(api GET "/documents/$id" | json_field status)
	case "$status" in ready | failed) break ;; esac
	sleep 1
done
[ "$status" = "ready" ] && ok "document reached 'ready'" || bad "document status is '$status'"
doc=$(api GET "/documents/$id")
printf '%s' "$doc" | grep -q '"hasArchive":true' && ok "searchable archive PDF was produced" || bad "no archive PDF"
hits=$(api GET "/search?q=4711")
printf '%s' "$hits" | grep -q "$id" && ok "OCR text is searchable (found 'Invoice number 4711')" || bad "OCR text not found by search"
sysstatus=$(api GET /system/status)
printf '%s' "$sysstatus" | grep -q '"ocrAvailable":true' && ok "system status reports OCR available" || bad "OCR not reported available"
printf '%s' "$sysstatus" | grep -q '"thumbnailerAvailable":true' && ok "thumbnails available" || bad "thumbnailer missing"
check "thumbnail renders" api GET "/documents/$id/thumbnail" -o /dev/null

# External programs the features rely on.
for bin in pdftotext pdftoppm pdfinfo pdftocairo gs tesseract ocrmypdf vips heif-convert; do
	check "binary present in image: $bin" "$ENGINE" exec "$NAME" sh -c "command -v $bin"
done
"$ENGINE" exec "$NAME" sh -c 'command -v pg_dump' >/dev/null 2>&1 && echo "  info  pg_dump is present (PostgreSQL backups available)" || echo "  info  pg_dump not in this image (only needed for PostgreSQL backups; see README)"

# Process and file ownership.
uidgid=$("$ENGINE" exec "$NAME" sh -c 'stat -c %u:%g /data/crate.db' 2>/dev/null || true)
user=$("$ENGINE" exec "$NAME" sh -c 'for d in /proc/[0-9]*; do [ "$(cat "$d/comm" 2>/dev/null)" = crate ] && stat -c %U "$d" && break; done' 2>/dev/null || true)
echo "  info  /data/crate.db is owned by ${uidgid:-?} inside the container; crate runs as ${user:-?}"
[ -n "$uidgid" ] && ok "database file exists in the data volume" || bad "no crate.db in /data"
check "crate does not run as root" sh -c "[ '$user' != root ] && [ -n '$user' ]"

health=$("$ENGINE" inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$NAME" 2>/dev/null || echo none)
if [ "$health" = "none" ]; then
	echo "  info  no HEALTHCHECK recorded (podman needs --format docker when building; make docker does this)"
else
	for _ in $(seq 1 30); do
		health=$("$ENGINE" inspect --format '{{.State.Health.Status}}' "$NAME")
		[ "$health" = "healthy" ] && break
		"$ENGINE" healthcheck run "$NAME" >/dev/null 2>&1 || true
		sleep 2
	done
	[ "$health" = "healthy" ] && ok "container healthcheck is healthy" || bad "container healthcheck is '$health'"
fi
check "crate healthcheck command succeeds" "$ENGINE" exec "$NAME" crate healthcheck

# Data survives a restart.
"$ENGINE" restart "$NAME" >/dev/null
for _ in $(seq 1 60); do curl -fsS "$BASE/healthz" >/dev/null 2>&1 && break; sleep 1; done
check "setup is not offered again after a restart" sh -c "curl -fsS '$BASE/api/v1/setup/status' | grep -q '\"needsSetup\":false'"

echo
if [ "$fail" -eq 0 ]; then
	echo "smoke test passed ($pass checks)"
else
	echo "smoke test FAILED ($fail of $((pass + fail)) checks)" >&2
	exit 1
fi
