import { assertEquals } from 'jsr:@std/assert@1'
import { buildClipBody, isClippable, normalizeServer, originPattern, parseTags } from './lib.js'

Deno.test('normalizeServer accepts hosts, schemes and base paths', () => {
  assertEquals(normalizeServer('crate.lan:8080')?.api, 'https://crate.lan:8080/api/v1')
  assertEquals(normalizeServer('http://crate.lan/')?.base, 'http://crate.lan')
  assertEquals(normalizeServer('https://x.example/crate/')?.api, 'https://x.example/crate/api/v1')
  assertEquals(normalizeServer('https://x.example/crate/api/v1')?.base, 'https://x.example/crate')
  assertEquals(normalizeServer(''), null)
  assertEquals(normalizeServer('ftp://x'), null)
})

Deno.test('originPattern is the origin with a wildcard path', () => {
  assertEquals(originPattern(normalizeServer('https://x.example/crate')), 'https://x.example/*')
})

Deno.test('parseTags trims and de-duplicates', () => {
  assertEquals(parseTags(' tax, 2024 ,, Tax;receipts\nnew  year'), ['tax', '2024', 'receipts', 'new year'])
  assertEquals(parseTags(undefined), [])
})

Deno.test('isClippable rejects browser pages', () => {
  assertEquals(isClippable('https://example.com/a'), true)
  assertEquals(isClippable('chrome://extensions'), false)
  assertEquals(isClippable('about:blank'), false)
  assertEquals(isClippable('https://chromewebstore.google.com/x'), false)
})

Deno.test('buildClipBody leaves out empty fields and honours the selection switch', () => {
  const page = { url: 'https://e.com/a', html: '<p>x</p>', title: 'T', selection: ' quote ' }
  assertEquals(buildClipBody({ page, title: '', includeSelection: false }), { url: 'https://e.com/a', html: '<p>x</p>', title: 'T' })
  assertEquals(buildClipBody({ page, title: ' Mine ', folderId: 'f1', tags: 'a, b', notes: 'n', includeSelection: true }), {
    url: 'https://e.com/a',
    html: '<p>x</p>',
    title: 'Mine',
    folderId: 'f1',
    tags: ['a', 'b'],
    notes: 'n',
    selection: ' quote ',
  })
})

Deno.test('manifest is Manifest V3 and works in Chrome and Firefox', async () => {
  const m = JSON.parse(await Deno.readTextFile(new URL('./manifest.json', import.meta.url)))
  assertEquals(m.manifest_version, 3)
  // No background script, so neither service_worker (Firefox) nor scripts (Chrome) is needed.
  assertEquals(m.background, undefined)
  assertEquals(typeof m.browser_specific_settings.gecko.id, 'string')
  for (const f of ['popup.html', 'options.html', 'capture.js', ...Object.values(m.icons)]) {
    await Deno.stat(new URL(`./${f}`, import.meta.url))
  }
})
