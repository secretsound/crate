import { filler } from './content'
import { rngFor } from './rand'

export interface PdfInput {
  title: string
  correspondent: string | null
  date: string | null
  text: string
  pageCount?: number
  /** Header accent color, rgb components in 0..1 */
  accent?: [number, number, number]
  paper?: 'a4' | 'letter'
  seed?: string
}

const SIZES = { a4: [595.28, 841.89], letter: [612, 792] } as const
const MARGIN = 56
const WRAP = 90

/** Restrict to printable ASCII so byte offsets equal string lengths. */
function ascii(s: string): string {
  return s
    .replace(/[\u2018\u2019]/g, "'")
    .replace(/[\u201c\u201d]/g, '"')
    .replace(/[\u2013\u2014]/g, '-')
    .replace(/\u2026/g, '...')
    .replace(/[^\x20-\x7e]/g, '?')
}

export function pdfString(s: string): string {
  return `(${ascii(s).replace(/[\\()]/g, (c) => `\\${c}`)})`
}

export function wrap(line: string, width = WRAP): string[] {
  if (line.length <= width) return [line]
  const out: string[] = []
  let rest = line
  while (rest.length > width) {
    let cut = rest.lastIndexOf(' ', width)
    if (cut <= 0) cut = width
    out.push(rest.slice(0, cut).trimEnd())
    rest = rest.slice(cut).trimStart()
  }
  if (rest) out.push(rest)
  return out
}

const n = (v: number) => (Math.round(v * 100) / 100).toString()

class Stream {
  ops: string[] = []
  rect(x: number, y: number, w: number, h: number, rgb: readonly [number, number, number]) {
    this.ops.push(`${rgb.map(n).join(' ')} rg ${n(x)} ${n(y)} ${n(w)} ${n(h)} re f`)
  }
  line(x1: number, y1: number, x2: number, y2: number, gray = 0.8, width = 0.6) {
    this.ops.push(`${n(gray)} G ${n(width)} w ${n(x1)} ${n(y1)} m ${n(x2)} ${n(y2)} l S`)
  }
  text(x: number, y: number, s: string, font: 'F1' | 'F2' | 'F3', size: number, gray = 0.1) {
    this.ops.push(`BT /${font} ${n(size)} Tf ${n(gray)} g ${n(x)} ${n(y)} Td ${pdfString(s)} Tj ET`)
  }
  toString() {
    return this.ops.join('\n')
  }
}

function isTableLine(line: string): boolean {
  return / {3,}/.test(line)
}

function isEmphasis(line: string): boolean {
  return /^(total|closing balance|net pay|subtotal)/i.test(line.trim())
}

function isTableHeader(line: string): boolean {
  return isTableLine(line) && /^(date|description|test|earnings)\b/i.test(line.trim())
}

export function generatePdf(input: PdfInput): Uint8Array {
  const [W, H] = SIZES[input.paper ?? 'letter']
  const accent = input.accent ?? [0.3, 0.35, 0.45]
  const pageCount = Math.max(1, input.pageCount ?? 1)
  const rng = rngFor(input.seed ?? input.title)

  const bodyLines: string[] = []
  for (const raw of input.text.split('\n')) {
    if (isTableLine(raw)) bodyLines.push(...wrap(raw, 96))
    else bodyLines.push(...wrap(raw))
  }
  const leading = 13
  const firstTop = H - 170
  const contTop = H - 100
  const bottom = 80
  const perFirst = Math.floor((firstTop - bottom) / leading)
  const perCont = Math.floor((contTop - bottom) / leading)
  const capacity = perFirst + perCont * (pageCount - 1)
  while (bodyLines.length < capacity - perCont / 2 && pageCount > 1) {
    bodyLines.push('', ...filler(rng, 3).flatMap((l) => wrap(l)))
  }

  const pages: string[] = []
  let cursor = 0
  for (let p = 0; p < pageCount; p++) {
    const s = new Stream()
    let y: number
    if (p === 0) {
      s.rect(0, H - 76, W, 76, accent)
      s.rect(MARGIN, H - 58, 22, 22, [1, 1, 1])
      s.rect(MARGIN + 5, H - 53, 12, 12, accent)
      s.text(MARGIN + 32, H - 47, input.correspondent ?? 'Document', 'F2', 15, 1)
      if (input.date) s.text(W - MARGIN - 70, H - 47, input.date, 'F1', 10, 1)
      s.text(MARGIN, H - 112, input.title, 'F2', 20)
      s.text(MARGIN, H - 132, [input.correspondent, input.date].filter(Boolean).join('  |  ') || 'Scanned document', 'F1', 10, 0.45)
      s.line(MARGIN, H - 146, W - MARGIN, H - 146, 0.75, 1)
      y = firstTop
    } else {
      s.rect(0, H - 8, W, 8, accent)
      s.text(MARGIN, H - 48, input.title, 'F2', 11, 0.35)
      s.line(MARGIN, H - 60, W - MARGIN, H - 60, 0.85)
      y = contTop
    }
    while (cursor < bodyLines.length && y >= bottom) {
      const line = bodyLines[cursor++] ?? ''
      if (isTableHeader(line)) {
        s.rect(MARGIN - 4, y - 4, W - 2 * MARGIN + 8, leading + 1, [0.93, 0.94, 0.96])
        s.text(MARGIN, y, line, 'F3', 8.5, 0.15)
      } else if (isEmphasis(line)) {
        s.line(MARGIN, y + leading - 2, W - MARGIN, y + leading - 2, 0.7)
        s.text(MARGIN, y, line, isTableLine(line) ? 'F3' : 'F2', isTableLine(line) ? 8.5 : 9.5, 0.05)
      } else if (isTableLine(line)) {
        s.text(MARGIN, y, line, 'F3', 8.5, 0.2)
        s.line(MARGIN, y - 3.5, W - MARGIN, y - 3.5, 0.92, 0.4)
      } else if (line) {
        s.text(MARGIN, y, line, 'F1', 9.5, 0.2)
      }
      y -= leading
    }
    s.line(MARGIN, 52, W - MARGIN, 52, 0.85)
    s.text(MARGIN, 38, `${input.correspondent ?? 'Crate'}  -  ${input.title}`.slice(0, 80), 'F1', 7.5, 0.55)
    s.text(W - MARGIN - 50, 38, `Page ${p + 1} of ${pageCount}`, 'F1', 7.5, 0.55)
    pages.push(s.toString())
  }

  return assemble(pages, W, H, input.title)
}

function assemble(contents: string[], W: number, H: number, title: string): Uint8Array {
  const objects: string[] = []
  const pageIds = contents.map((_, i) => 6 + i * 2)
  objects[1] = '<< /Type /Catalog /Pages 2 0 R >>'
  objects[2] = `<< /Type /Pages /Kids [${pageIds.map((id) => `${id} 0 R`).join(' ')}] /Count ${contents.length} >>`
  objects[3] = '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>'
  objects[4] = '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>'
  objects[5] = '<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>'
  contents.forEach((content, i) => {
    const pageId = 6 + i * 2
    objects[pageId] =
      `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${n(W)} ${n(H)}] ` +
      `/Resources << /Font << /F1 3 0 R /F2 4 0 R /F3 5 0 R >> >> /Contents ${pageId + 1} 0 R >>`
    objects[pageId + 1] = `<< /Length ${content.length} >>\nstream\n${content}\nendstream`
  })
  const infoId = 6 + contents.length * 2
  objects[infoId] = `<< /Title ${pdfString(title)} /Producer (Crate mock) >>`

  let out = '%PDF-1.4\n'
  const offsets: number[] = []
  for (let id = 1; id <= infoId; id++) {
    offsets[id] = out.length
    out += `${id} 0 obj\n${objects[id]}\nendobj\n`
  }
  const xrefAt = out.length
  out += `xref\n0 ${infoId + 1}\n0000000000 65535 f \n`
  for (let id = 1; id <= infoId; id++) out += `${String(offsets[id]).padStart(10, '0')} 00000 n \n`
  out += `trailer\n<< /Size ${infoId + 1} /Root 1 0 R /Info ${infoId} 0 R >>\nstartxref\n${xrefAt}\n%%EOF\n`
  return new TextEncoder().encode(out)
}
