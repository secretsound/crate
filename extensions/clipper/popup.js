import { buildClipBody, errorFromResponse, isClippable, normalizeServer, originPattern, parseTags } from './lib.js'

const ext = globalThis.browser ?? globalThis.chrome
const $ = (id) => document.getElementById(id)

const els = {
  setup: $('setup'),
  form: $('form'),
  title: $('title'),
  url: $('url'),
  folder: $('folder'),
  tags: $('tags'),
  notes: $('notes'),
  selectionRow: $('selection-row'),
  selection: $('selection'),
  preview: $('selection-preview'),
  save: $('save'),
  status: $('status'),
}

let tab
let settings
let server
let page = { selection: '' }

function say(text, kind = '') {
  els.status.textContent = text
  els.status.className = kind
}

function openOptions() {
  void ext.runtime.openOptionsPage()
  window.close()
}
$('setup-btn').addEventListener('click', openOptions)
$('open-options').addEventListener('click', (e) => {
  e.preventDefault()
  openOptions()
})

async function api(path, init = {}) {
  const res = await fetch(`${server.api}${path}`, {
    ...init,
    headers: { Authorization: `Bearer ${settings.token}`, ...(init.headers ?? {}) },
  })
  if (!res.ok) throw new Error(await errorFromResponse(res))
  return res
}

async function loadFolders() {
  try {
    const res = await api('/folders')
    const data = await res.json()
    const items = data.items ?? data
    const byId = new Map(items.map((f) => [f.id, f]))
    const depth = (f) => {
      let n = 0
      for (let p = f; p?.parentId && byId.has(p.parentId) && n < 10; p = byId.get(p.parentId)) n++
      return n
    }
    for (const f of items.sort((a, b) => a.name.localeCompare(b.name))) {
      const opt = document.createElement('option')
      opt.value = f.id
      opt.textContent = `${'\u2003'.repeat(depth(f))}${f.name}`
      els.folder.append(opt)
    }
    if (settings.folderId && byId.has(settings.folderId)) els.folder.value = settings.folderId
  } catch {
    // The folder list is a convenience; saving to the inbox still works.
  }
}

async function init() {
  settings = (await ext.storage.local.get(['serverUrl', 'token', 'folderId', 'tags'])) ?? {}
  server = normalizeServer(settings.serverUrl)
  if (!server || !settings.token) {
    els.setup.hidden = false
    return
  }
  const tabs = await ext.tabs.query({ active: true, currentWindow: true })
  tab = tabs[0]
  if (!tab?.id || !isClippable(tab.url ?? '')) {
    say('This page cannot be saved. Open a regular web page.', 'error')
    return
  }
  els.form.hidden = false
  els.title.value = tab.title ?? ''
  els.url.textContent = tab.url
  els.tags.value = settings.tags ?? ''
  void loadFolders()

  try {
    const [res] = await ext.scripting.executeScript({
      target: { tabId: tab.id },
      func: () => ({ selection: String(getSelection?.() ?? ''), title: document.title }),
    })
    page.selection = res?.result?.selection ?? ''
    if (res?.result?.title) els.title.value = res.result.title
  } catch {
    // injection blocked; capture below reports it
  }
  if (page.selection.trim()) {
    els.selectionRow.hidden = false
    const text = page.selection.trim().replace(/\s+/g, ' ')
    els.preview.textContent = `“${text.length > 60 ? `${text.slice(0, 60)}…` : text}”`
  }
}

async function ensureAccess() {
  const pattern = originPattern(server)
  if (await ext.permissions.contains({ origins: [pattern] })) return true
  return ext.permissions.request({ origins: [pattern] })
}

els.form.addEventListener('submit', async (e) => {
  e.preventDefault()
  els.save.disabled = true
  say('Saving…')
  try {
    // Must come first: the permission prompt needs the click's user gesture.
    if (!(await ensureAccess())) throw new Error('Allow access to your Crate server to save pages.')
    await ext.scripting.executeScript({ target: { tabId: tab.id }, files: ['capture.js'] })
    const [res] = await ext.scripting.executeScript({ target: { tabId: tab.id }, func: () => globalThis.__crateCapture() })
    const captured = res?.result
    if (!captured?.html) throw new Error('Could not read the page.')
    const body = buildClipBody({
      page: captured,
      title: els.title.value,
      folderId: els.folder.value,
      tags: els.tags.value,
      notes: els.notes.value,
      includeSelection: els.selection.checked && !els.selectionRow.hidden,
    })
    const saved = await (await api('/clip', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })).json()
    await ext.storage.local.set({ tags: parseTags(els.tags.value).join(', '), folderId: els.folder.value })
    say('Saved to Crate.', 'ok')
    const link = document.createElement('a')
    link.className = 'link'
    link.href = `${server.base}/documents/${saved.id}`
    link.target = '_blank'
    link.rel = 'noopener'
    link.textContent = ' Open'
    els.status.append(link)
  } catch (err) {
    say(err instanceof Error ? err.message : String(err), 'error')
    els.save.disabled = false
  }
})

init().catch((err) => say(String(err), 'error'))
