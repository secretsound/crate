import { accentHsl, hslCss } from './color'
import type { Kind } from './content'
import { int, rngFor, type Rng } from './rand'

export interface ThumbInput {
  id: string
  title: string
  kind: Kind
  mimeType: string
  correspondentId: string | null
  correspondent: string | null
}

function esc(s: string): string {
  return s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)
}

function clip(s: string, max: number): string {
  return s.length > max ? `${s.slice(0, max - 1)}…` : s
}

function textLines(rng: Rng, x: number, y: number, w: number, count: number, gap = 11): string {
  let out = ''
  for (let i = 0; i < count; i++) {
    const last = i === count - 1 || rng() < 0.12
    const lw = last ? w * (0.3 + rng() * 0.4) : w * (0.82 + rng() * 0.18)
    out += `<rect x="${x}" y="${y + i * gap}" width="${lw.toFixed(1)}" height="4" rx="2" fill="#d4d4d8"/>`
    if (last && i < count - 1) {
      y += gap * 0.6
    }
  }
  return out
}

function table(rng: Rng, x: number, y: number, w: number, rows: number, accent: string): string {
  let out = `<rect x="${x}" y="${y}" width="${w}" height="14" fill="${accent}" opacity="0.14"/>`
  out += `<rect x="${x + 6}" y="${y + 5}" width="${w * 0.3}" height="4" rx="2" fill="${accent}" opacity="0.6"/>`
  out += `<rect x="${x + w - 46}" y="${y + 5}" width="40" height="4" rx="2" fill="${accent}" opacity="0.6"/>`
  for (let i = 0; i < rows; i++) {
    const ry = y + 20 + i * 12
    out += `<rect x="${x + 6}" y="${ry}" width="${(w * (0.35 + rng() * 0.3)).toFixed(1)}" height="4" rx="2" fill="#d4d4d8"/>`
    out += `<rect x="${x + w - 6 - 30 - int(rng, 0, 10)}" y="${ry}" width="30" height="4" rx="2" fill="#a1a1aa"/>`
    out += `<line x1="${x}" y1="${ry + 8}" x2="${x + w}" y2="${ry + 8}" stroke="#f0f0f2" stroke-width="1"/>`
  }
  const ty = y + 22 + rows * 12
  out += `<rect x="${x + w - 110}" y="${ty}" width="110" height="16" fill="#f4f4f5"/>`
  out += `<rect x="${x + w - 104}" y="${ty + 6}" width="36" height="4" rx="2" fill="#71717a"/>`
  out += `<rect x="${x + w - 46}" y="${ty + 6}" width="40" height="4" rx="2" fill="#27272a"/>`
  return out
}

function photo(rng: Rng, input: ThumbInput): string {
  const h1 = int(rng, 0, 359)
  const h2 = (h1 + int(rng, 40, 120)) % 360
  let blobs = ''
  for (let i = 0; i < 4; i++) {
    blobs += `<circle cx="${int(rng, 20, 280)}" cy="${int(rng, 20, 380)}" r="${int(rng, 50, 130)}" fill="hsl(${(h1 + i * 30) % 360} 60% 75%)" opacity="0.45"/>`
  }
  return svg(300, 400,
    `<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="hsl(${h1} 45% 72%)"/><stop offset="1" stop-color="hsl(${h2} 40% 52%)"/></linearGradient>` +
    `<filter id="b"><feGaussianBlur stdDeviation="18"/></filter></defs>` +
    `<rect width="300" height="400" fill="url(#g)"/><g filter="url(#b)">${blobs}</g>` +
    `<rect x="0" y="352" width="300" height="48" fill="#000" opacity="0.18"/>` +
    `<text x="14" y="381" font-family="system-ui, sans-serif" font-size="13" fill="#fff" opacity="0.9">${esc(clip(input.title, 36))}</text>`)
}

function receipt(rng: Rng, input: ThumbInput, accent: string): string {
  const photoBg = input.mimeType.startsWith('image/')
  const W = photoBg ? 300 : 210
  const H = 420
  const pw = 170
  const px = (W - pw) / 2
  let body = `<rect x="${px + pw * 0.2}" y="28" width="${pw * 0.6}" height="10" rx="2" fill="${accent}"/>`
  body += `<text x="${W / 2}" y="54" text-anchor="middle" font-family="ui-monospace, monospace" font-size="8" fill="#52525b">${esc(clip((input.correspondent ?? 'STORE').toUpperCase(), 24))}</text>`
  for (let i = 0; i < int(rng, 7, 11); i++) {
    const y = 72 + i * 13
    body += `<rect x="${px + 12}" y="${y}" width="${int(rng, 50, 95)}" height="4" rx="1" fill="#c4c4c8"/>`
    body += `<rect x="${px + pw - 42}" y="${y}" width="30" height="4" rx="1" fill="#a1a1aa"/>`
  }
  body += `<line x1="${px + 12}" y1="230" x2="${px + pw - 12}" y2="230" stroke="#a1a1aa" stroke-dasharray="3 2"/>`
  body += `<rect x="${px + 12}" y="242" width="40" height="6" rx="1" fill="#3f3f46"/><rect x="${px + pw - 52}" y="242" width="40" height="6" rx="1" fill="#3f3f46"/>`
  body += textLines(rng, px + 30, 270, pw - 60, 3, 10)
  for (let i = 0; i < 26; i++) {
    const bw = int(rng, 1, 3)
    body += `<rect x="${px + 30 + i * 4.3}" y="320" width="${bw}" height="26" fill="#27272a"/>`
  }
  const zig = Array.from({ length: 18 }, (_, i) => `${px + (i * pw) / 17},${H - 30 + (i % 2) * 6}`).join(' ')
  const paper = `<polygon points="${px},14 ${px + pw},14 ${zig.split(' ').reverse().join(' ')}" fill="#fff"/>`
  if (photoBg) {
    const h = int(rng, 20, 45)
    return svg(W, H,
      `<defs><radialGradient id="g" cx="0.4" cy="0.35" r="0.9"><stop offset="0" stop-color="hsl(${h} 25% 62%)"/><stop offset="1" stop-color="hsl(${h} 30% 32%)"/></radialGradient></defs>` +
      `<rect width="${W}" height="${H}" fill="url(#g)"/>` +
      `<g transform="rotate(${(rng() * 6 - 3).toFixed(1)} ${W / 2} ${H / 2})"><g opacity="0.25" transform="translate(4 6)"><polygon points="${px},14 ${px + pw},14 ${px + pw},${H - 24} ${px},${H - 24}" fill="#000"/></g>${paper}${body}</g>`)
  }
  return svg(W, H, `<rect width="${W}" height="${H}" fill="#f4f4f5"/>${paper}${body}`)
}

function page(rng: Rng, input: ThumbInput, accent: string): string {
  const k = input.kind
  const tabular = k === 'invoice' || k === 'utility' || k === 'bank' || k === 'payslip' || k === 'mortgage' || k === 'tax'
  const letterish = k === 'letter' || k === 'medical' || k === 'contract' || k === 'warranty' || k === 'insurance'
  let body = ''
  let y: number
  if (k === 'note') {
    body += `<text x="24" y="40" font-family="ui-monospace, monospace" font-size="10" fill="#3f3f46">${esc(clip(input.title, 38))}</text>`
    body += textLines(rng, 24, 58, 250, 22, 12)
    return svg(300, 400, `<rect width="300" height="400" fill="#fff"/>${body}`)
  }
  if (letterish) {
    body += `<rect x="24" y="24" width="28" height="28" rx="6" fill="${accent}"/>`
    body += `<text x="60" y="37" font-family="system-ui, sans-serif" font-size="9" font-weight="600" fill="#3f3f46">${esc(clip(input.correspondent ?? '', 30))}</text>`
    body += `<rect x="60" y="43" width="80" height="3" rx="1.5" fill="#d4d4d8"/>`
    body += `<rect x="24" y="66" width="252" height="1" fill="${accent}" opacity="0.5"/>`
    y = 82
  } else {
    body += `<rect width="300" height="54" fill="${accent}"/>`
    body += `<rect x="20" y="15" width="24" height="24" rx="4" fill="#fff" opacity="0.92"/><rect x="26" y="21" width="12" height="12" rx="2" fill="${accent}"/>`
    body += `<text x="52" y="31" font-family="system-ui, sans-serif" font-size="10" font-weight="600" fill="#fff">${esc(clip(input.correspondent ?? 'Document', 28))}</text>`
    body += `<rect x="226" y="24" width="54" height="4" rx="2" fill="#fff" opacity="0.65"/>`
    y = 72
  }
  body += `<text x="24" y="${y + 10}" font-family="system-ui, sans-serif" font-size="12" font-weight="700" fill="#18181b">${esc(clip(input.title, 34))}</text>`
  y += 26
  if (tabular) {
    body += textLines(rng, 24, y, 120, 3, 9)
    body += textLines(rng, 176, y, 100, 3, 9)
    y += 40
    body += table(rng, 24, y, 252, int(rng, 5, 9), accent)
    y += 150
    body += textLines(rng, 24, Math.min(y, 330), 252, 4)
  } else {
    body += textLines(rng, 24, y, 252, 6)
    y += 80
    body += textLines(rng, 24, y, 252, 7)
    y += 92
    body += textLines(rng, 24, y, 252, 5)
    if (k === 'contract' || k === 'letter') {
      body += `<path d="M30 372 c10 -14 20 8 30 -4 s16 -10 26 2 s12 4 20 -6" stroke="#1e3a8a" stroke-width="1.4" fill="none"/>`
    }
  }
  return svg(300, 400, `<rect width="300" height="400" fill="#fff"/>${body}`)
}

function svg(w: number, h: number, inner: string): string {
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">${inner}</svg>`
}

export function generateThumbnail(input: ThumbInput): string {
  const rng = rngFor(`thumb:${input.id}`)
  const accent = hslCss(accentHsl(input.correspondentId))
  if (input.kind === 'receipt') return receipt(rng, input, accent)
  if (input.mimeType.startsWith('image/') && input.kind === 'photo') return photo(rng, input)
  return page(rng, input, accent)
}
