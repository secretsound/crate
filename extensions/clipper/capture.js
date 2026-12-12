// Injected into the page by the popup. Serialises the live DOM into one
// self-contained HTML file: scripts removed, stylesheets inlined, and small
// images and fonts embedded as data URLs. Best effort: whatever cannot be
// fetched keeps an absolute URL, so the snapshot still renders online.
;(() => {
  const BUDGET = 8 * 1024 * 1024
  const MAX_ASSET = 400 * 1024

  async function capture() {
    let used = 0
    const cache = new Map()

    function abs(url, base) {
      try {
        return new URL(url, base).href
      } catch {
        return url
      }
    }

    async function dataUrl(url) {
      if (cache.has(url)) return cache.get(url)
      let out = null
      try {
        if (used < BUDGET) {
          const res = await fetch(url, { credentials: 'include' })
          if (res.ok) {
            const blob = await res.blob()
            if (blob.size <= MAX_ASSET && used + blob.size <= BUDGET) {
              out = await new Promise((resolve, reject) => {
                const r = new FileReader()
                r.onload = () => resolve(r.result)
                r.onerror = () => reject(r.error)
                r.readAsDataURL(blob)
              })
              used += blob.size
            }
          }
        }
      } catch {
        // cross-origin without CORS: keep the absolute URL
      }
      cache.set(url, out)
      return out
    }

    async function inlineCssUrls(css, base) {
      const re = /url\(\s*(['"]?)(.*?)\1\s*\)/g
      const jobs = []
      css.replace(re, (m, _q, ref) => {
        if (ref && !/^(data:|#|about:)/i.test(ref)) jobs.push(ref)
        return m
      })
      const resolved = new Map()
      await Promise.all(
        [...new Set(jobs)].map(async (ref) => {
          const url = abs(ref, base)
          resolved.set(ref, (await dataUrl(url)) ?? url)
        }),
      )
      return css.replace(re, (m, _q, ref) => (resolved.has(ref) ? `url("${resolved.get(ref)}")` : m))
    }

    async function sheetToCss(sheet, depth = 0) {
      const base = sheet.href || document.baseURI
      let css = ''
      let rules
      try {
        rules = sheet.cssRules
      } catch {
        rules = null
      }
      if (!rules) {
        if (!sheet.href) return ''
        try {
          const res = await fetch(sheet.href, { credentials: 'include' })
          if (!res.ok) return ''
          return await inlineCssUrls(await res.text(), sheet.href)
        } catch {
          return ''
        }
      }
      for (const rule of rules) {
        if (rule.type === CSSRule.IMPORT_RULE && rule.styleSheet && depth < 4) css += (await sheetToCss(rule.styleSheet, depth + 1)) + '\n'
        else css += rule.cssText + '\n'
      }
      return inlineCssUrls(css, base)
    }

    const doc = document
    const clone = doc.documentElement.cloneNode(true)

    // Live and cloned trees have the same shape, so queries line up by index.
    const live = (sel) => [...doc.documentElement.querySelectorAll(sel)]
    const copy = (sel) => [...clone.querySelectorAll(sel)]

    // Styles.
    const liveStyles = live('link[rel~="stylesheet"], style')
    const copyStyles = copy('link[rel~="stylesheet"], style')
    for (let i = 0; i < liveStyles.length; i++) {
      const src = liveStyles[i]
      const dst = copyStyles[i]
      if (!dst) continue
      const sheet = src.sheet
      let css = ''
      if (sheet) css = await sheetToCss(sheet)
      else if (src.tagName === 'STYLE') css = await inlineCssUrls(src.textContent ?? '', doc.baseURI)
      if (src.tagName === 'LINK' && !css) {
        if (src.href) dst.setAttribute('href', src.href)
        continue
      }
      const style = clone.ownerDocument.createElement('style')
      if (src.media) style.setAttribute('media', src.media)
      style.textContent = css
      dst.replaceWith(style)
    }
    // Constructed stylesheets (common in component libraries).
    if (doc.adoptedStyleSheets?.length) {
      let css = ''
      for (const s of doc.adoptedStyleSheets) for (const r of s.cssRules) css += r.cssText + '\n'
      if (css) {
        const style = clone.ownerDocument.createElement('style')
        style.textContent = await inlineCssUrls(css, doc.baseURI)
        clone.querySelector('head')?.append(style)
      }
    }
    for (const el of copy('[style*="url("]')) el.setAttribute('style', await inlineCssUrls(el.getAttribute('style') ?? '', doc.baseURI))

    // Images.
    const liveImgs = live('img')
    const copyImgs = copy('img')
    for (let i = 0; i < liveImgs.length; i++) {
      const src = liveImgs[i]
      const dst = copyImgs[i]
      if (!dst) continue
      const url = src.currentSrc || src.src
      dst.removeAttribute('srcset')
      dst.removeAttribute('sizes')
      dst.removeAttribute('loading')
      if (!url || url.startsWith('data:')) continue
      dst.setAttribute('src', (await dataUrl(url)) ?? url)
    }
    for (const el of copy('source[srcset]')) el.remove()

    // Everything that could run or phone home.
    for (const el of copy('script, noscript, iframe, object, embed, base, link[rel~="preload"], link[rel~="modulepreload"], link[rel~="prefetch"]')) el.remove()
    for (const el of clone.querySelectorAll('*')) {
      for (const attr of [...el.attributes]) {
        if (/^on/i.test(attr.name)) el.removeAttribute(attr.name)
        else if ((attr.name === 'href' || attr.name === 'src' || attr.name === 'action') && /^\s*javascript:/i.test(attr.value)) el.setAttribute(attr.name, '#')
      }
    }
    // Links stay clickable and absolute.
    for (const a of clone.querySelectorAll('a[href]')) a.setAttribute('href', abs(a.getAttribute('href'), doc.baseURI))

    const head = clone.querySelector('head')
    if (head) {
      const meta = clone.ownerDocument.createElement('meta')
      meta.setAttribute('charset', 'utf-8')
      head.prepend(meta)
    }
    const stamp = `<!-- Saved from ${location.href} on ${new Date().toISOString()} by Crate Web Clipper -->\n`
    const doctype = doc.doctype ? `<!DOCTYPE ${doc.doctype.name}>\n` : '<!DOCTYPE html>\n'
    return {
      url: location.href,
      title: doc.title || location.hostname,
      selection: String(getSelection?.() ?? ''),
      html: doctype + stamp + clone.outerHTML,
    }
  }

  globalThis.__crateCapture = capture
})()
