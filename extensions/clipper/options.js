import { errorFromResponse, normalizeServer, originPattern, parseTags } from './lib.js'

const ext = globalThis.browser ?? globalThis.chrome
const $ = (id) => document.getElementById(id)
const status = $('status')

function say(text, kind = '') {
  status.textContent = text
  status.className = kind
}

async function load() {
  const s = (await ext.storage.local.get(['serverUrl', 'token', 'folderId', 'tags'])) ?? {}
  $('server').value = s.serverUrl ?? ''
  $('token').value = s.token ?? ''
  $('folder').value = s.folderId ?? ''
  $('tags').value = s.tags ?? ''
}

$('form').addEventListener('submit', async (e) => {
  e.preventDefault()
  const server = normalizeServer($('server').value)
  const token = $('token').value.trim()
  if (!server) return say('Enter the address of your Crate server, like https://crate.example.com.', 'error')
  say('Checking…')
  try {
    // The click is the user gesture the permission prompt needs.
    const pattern = originPattern(server)
    const granted = (await ext.permissions.contains({ origins: [pattern] })) || (await ext.permissions.request({ origins: [pattern] }))
    if (!granted) return say('Access to your Crate server was not granted.', 'error')
    const res = await fetch(`${server.api}/folders`, { headers: { Authorization: `Bearer ${token}` } })
    if (!res.ok) return say(await errorFromResponse(res), 'error')
    await ext.storage.local.set({
      serverUrl: server.base,
      token,
      folderId: $('folder').value.trim(),
      tags: parseTags($('tags').value).join(', '),
    })
    say('Saved. The server answered, so you are ready to clip.', 'ok')
  } catch (err) {
    say(`Could not reach the server: ${err instanceof Error ? err.message : err}`, 'error')
  }
})

load().catch((err) => say(String(err), 'error'))
