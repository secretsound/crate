/**
 * Archive-number labels: ASN range parsing, sheet presets, page layout math
 * and the QR payloads that Crate prints and reads back.
 *
 * All sizes are millimetres so the print stylesheet can use `mm` units and
 * the labels line up with the sticker sheet.
 */

export interface SheetPreset {
  id: 'avery5160' | 'l7160' | 'l4731' | 'plain'
  /** Brand and product code shown in the picker. */
  name: string
  paper: 'letter' | 'a4'
  pageWidth: number
  pageHeight: number
  columns: number
  rows: number
  labelWidth: number
  labelHeight: number
  /** Offset of the first label from the top-left paper corner. */
  marginTop: number
  marginLeft: number
  /** Space between neighbouring labels. */
  gapX: number
  gapY: number
}

const IN = 25.4

export const SHEET_PRESETS: readonly SheetPreset[] = [
  {
    id: 'avery5160',
    name: 'Avery 5160',
    paper: 'letter',
    pageWidth: 8.5 * IN,
    pageHeight: 11 * IN,
    columns: 3,
    rows: 10,
    labelWidth: 2.625 * IN,
    labelHeight: 1 * IN,
    marginTop: 0.5 * IN,
    marginLeft: 0.21975 * IN,
    gapX: 0.125 * IN,
    gapY: 0,
  },
  {
    id: 'l7160',
    name: 'Avery L7160',
    paper: 'a4',
    pageWidth: 210,
    pageHeight: 297,
    columns: 3,
    rows: 7,
    labelWidth: 63.5,
    labelHeight: 38.1,
    marginTop: 15.15,
    marginLeft: 7.21,
    gapX: 2.54,
    gapY: 0,
  },
  {
    id: 'l4731',
    name: 'Avery L4731',
    paper: 'a4',
    pageWidth: 210,
    pageHeight: 297,
    columns: 7,
    rows: 27,
    labelWidth: 25.4,
    labelHeight: 10,
    marginTop: 13.5,
    marginLeft: 8.48,
    gapX: 2.54,
    gapY: 0,
  },
  {
    id: 'plain',
    name: 'Plain list',
    paper: 'a4',
    pageWidth: 210,
    pageHeight: 297,
    columns: 4,
    rows: 9,
    labelWidth: 45,
    labelHeight: 30,
    marginTop: 13.5,
    marginLeft: 15,
    gapX: 0,
    gapY: 0,
  },
]

export function sheetPreset(id: string): SheetPreset {
  return SHEET_PRESETS.find((p) => p.id === id) ?? SHEET_PRESETS[0]!
}

export const MAX_LABELS = 5000

/**
 * Parses "1-30", "5", "1-10, 20-25" into a sorted, de-duplicated list.
 * Returns an error code instead of throwing so forms can show a message.
 */
export function parseAsnRange(input: string, max = MAX_LABELS): { asns: number[]; error?: 'empty' | 'invalid' | 'tooMany' } {
  const text = input.trim()
  if (!text) return { asns: [], error: 'empty' }
  const set = new Set<number>()
  for (const part of text.split(/[\s,;]+/)) {
    if (!part) continue
    const m = /^(\d{1,12})(?:\s*[-–]\s*(\d{1,12}))?$/.exec(part)
    if (!m) return { asns: [], error: 'invalid' }
    const from = Number(m[1])
    const to = m[2] === undefined ? from : Number(m[2])
    if (from < 1 || to < from) return { asns: [], error: 'invalid' }
    if (set.size + (to - from + 1) > max) return { asns: [], error: 'tooMany' }
    for (let n = from; n <= to; n++) set.add(n)
  }
  return { asns: [...set].sort((a, b) => a - b) }
}

/** Compact "1-30, 45" text for a sorted list of numbers (the inverse of parseAsnRange). */
export function formatAsnRange(asns: readonly number[]): string {
  const parts: string[] = []
  let i = 0
  while (i < asns.length) {
    let j = i
    while (j + 1 < asns.length && asns[j + 1] === asns[j]! + 1) j++
    parts.push(j > i ? `${asns[i]}-${asns[j]}` : String(asns[i]))
    i = j + 1
  }
  return parts.join(', ')
}

export interface LabelCell {
  /** Archive number, or null for a skipped (already used) position. */
  asn: number | null
  /** Position of the cell's top-left corner on the page, in mm. */
  x: number
  y: number
  width: number
  height: number
}

export interface LabelPage {
  index: number
  cells: LabelCell[]
}

export interface LayoutResult {
  preset: SheetPreset
  perPage: number
  pages: LabelPage[]
}

/**
 * Lays the numbers out on sheets, left to right then top to bottom.
 * `skip` leaves the first N positions blank, for a partly used sheet.
 */
export function layoutLabels(preset: SheetPreset, asns: readonly number[], skip = 0): LayoutResult {
  const perPage = preset.columns * preset.rows
  const lead = Math.max(0, Math.min(Math.trunc(skip) || 0, perPage - 1))
  const slots: (number | null)[] = [...Array<number | null>(lead).fill(null), ...asns]
  const pages: LabelPage[] = []
  for (let start = 0; start < slots.length; start += perPage) {
    const cells: LabelCell[] = []
    slots.slice(start, start + perPage).forEach((asn, i) => {
      const col = i % preset.columns
      const row = Math.floor(i / preset.columns)
      cells.push({
        asn,
        x: round(preset.marginLeft + col * (preset.labelWidth + preset.gapX)),
        y: round(preset.marginTop + row * (preset.labelHeight + preset.gapY)),
        width: round(preset.labelWidth),
        height: round(preset.labelHeight),
      })
    })
    pages.push({ index: pages.length, cells })
  }
  return { preset, perPage, pages }
}

function round(n: number) {
  return Math.round(n * 1000) / 1000
}

/** True when the sheet geometry fits on its paper (guards the presets). */
export function sheetFits(p: SheetPreset): boolean {
  const width = p.marginLeft + p.columns * p.labelWidth + (p.columns - 1) * p.gapX
  const height = p.marginTop + p.rows * p.labelHeight + (p.rows - 1) * p.gapY
  return width <= p.pageWidth + 0.01 && height <= p.pageHeight + 0.01
}

export interface LabelBox {
  /** Square QR code size and its offset inside the label. */
  qr: number
  qrX: number
  qrY: number
  /** Where the number text goes; `side` puts it beside the QR, else below. */
  textX: number
  textY: number
  textWidth: number
  textHeight: number
  fontSize: number
  side: boolean
}

/** Splits a label into a QR square (with quiet zone) and the readable number. */
export function labelBox(width: number, height: number, padding = 1): LabelBox {
  const wide = width >= height * 1.6
  if (wide) {
    const qr = Math.max(0, Math.min(height - 2 * padding, width * 0.5))
    const textX = padding * 2 + qr
    return {
      qr,
      qrX: padding,
      qrY: (height - qr) / 2,
      textX,
      textY: 0,
      textWidth: Math.max(0, width - textX - padding),
      textHeight: height,
      fontSize: Math.max(2, Math.min(height * 0.32, 5)),
      side: true,
    }
  }
  const textHeight = Math.min(height * 0.22, 6)
  const qr = Math.max(0, Math.min(width - 2 * padding, height - textHeight - 2 * padding))
  return {
    qr,
    qrX: (width - qr) / 2,
    qrY: padding,
    textX: 0,
    textY: height - textHeight,
    textWidth: width,
    textHeight,
    fontSize: Math.max(2, textHeight * 0.7),
    side: false,
  }
}

// ---- QR payloads

export const COVER_PREFIX = 'CRATE-COVER:'
export const SPLIT_PAYLOADS = ['PATCHT', 'CRATE-SPLIT']

/** The text a label's QR code carries: a link that opens the document. */
export function asnPayload(asn: number, origin = '', basePath = ''): string {
  const path = `${basePath.replace(/\/+$/, '')}/asn/${asn}`
  return origin ? `${origin.replace(/\/+$/, '')}${path}` : path
}

export type QrPayload =
  | { kind: 'asn'; asn: number }
  | { kind: 'cover'; token: string }
  | { kind: 'split' }
  | { kind: 'unknown' }

const ASN_URL = /^(?:https?:\/\/[^/\s]+)?(?:\/[^\s?#]*)?\/asn\/(\d{1,12})\/?(?:[?#]\S*)?$/i
const ASN_TEXT = /^(?:CRATE[-: ]?)?ASN[-: ]*(\d{1,12})$/i

/** Reads what a scanned QR code means to Crate. Mirrors the server's barcode classifier. */
export function parseQrPayload(raw: string): QrPayload {
  const text = raw.trim()
  if (SPLIT_PAYLOADS.some((p) => p.toLowerCase() === text.toLowerCase())) return { kind: 'split' }
  if (text.toUpperCase().startsWith(COVER_PREFIX)) {
    const token = text.slice(COVER_PREFIX.length).trim()
    return token ? { kind: 'cover', token } : { kind: 'unknown' }
  }
  const m = ASN_URL.exec(text) ?? ASN_TEXT.exec(text)
  if (m) {
    const asn = Number(m[1])
    if (asn >= 1) return { kind: 'asn', asn }
  }
  return { kind: 'unknown' }
}

/** First number in a list that is free, or the next number after the highest. */
export function nextAfter(used: readonly number[]): number {
  return used.reduce((max, n) => (n > max ? n : max), 0) + 1
}
