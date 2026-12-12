// Pure helpers shared by the popup and the options page. No browser APIs here,
// so `deno test` can cover them.

/** Turns what the user typed into a server origin plus base path, or null. */
export function normalizeServer(input) {
  const raw = String(input ?? '').trim()
  if (!raw) return null
  let url
  try {
    url = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `https://${raw}`)
  } catch {
    return null
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return null
  // Keep a sub-path (CRATE_BASE_PATH) but drop a trailing /api/v1 and slashes.
  const path = url.pathname.replace(/\/api\/v1\/?$/, '').replace(/\/+$/, '')
  return { origin: url.origin, base: `${url.origin}${path}`, api: `${url.origin}${path}/api/v1` }
}

/** The host permission pattern for a server, for permissions.request. */
export function originPattern(server) {
  return `${server.origin}/*`
}

/** "tax, 2024 ,, tax" -> ["tax", "2024"] (case-insensitive de-dupe, order kept). */
export function parseTags(input) {
  const seen = new Set()
  const out = []
  for (const part of String(input ?? '').split(/[,;\n]/)) {
    const tag = part.trim().replace(/\s+/g, ' ')
    const key = tag.toLowerCase()
    if (!tag || seen.has(key)) continue
    seen.add(key)
    out.push(tag)
  }
  return out
}

/** Pages the extension cannot read (browser UI, stores). */
export function isClippable(url) {
  try {
    const u = new URL(url)
    if (u.protocol !== 'http:' && u.protocol !== 'https:') return false
    if (u.hostname === 'chrome.google.com' || u.hostname === 'chromewebstore.google.com' || u.hostname === 'addons.mozilla.org') return false
    return true
  } catch {
    return false
  }
}

/** Body of POST /api/v1/clip. Empty optional fields are left out. */
export function buildClipBody({ page, title, folderId, tags, notes, includeSelection }) {
  const body = { url: page.url, html: page.html, title: String(title || page.title || '').trim() }
  if (folderId) body.folderId = folderId
  const names = parseTags(Array.isArray(tags) ? tags.join(',') : tags)
  if (names.length) body.tags = names
  const note = String(notes ?? '').trim()
  if (note) body.notes = note
  if (includeSelection && page.selection && page.selection.trim()) body.selection = page.selection
  return body
}

/** A short message for a failed API response. */
export async function errorFromResponse(res) {
  let detail = ''
  try {
    const data = await res.clone().json()
    detail = data?.error?.message ?? data?.message ?? ''
  } catch {
    // not JSON
  }
  if (res.status === 401) return 'The token was rejected. Check it in the options.'
  if (res.status === 403) return 'This token cannot write. Create one with the write scope.'
  if (res.status === 413) return 'The page is larger than the server accepts.'
  return detail || `Server answered ${res.status}.`
}
