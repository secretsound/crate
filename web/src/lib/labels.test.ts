import { describe, expect, it } from 'vitest'
import {
  asnPayload,
  formatAsnRange,
  labelBox,
  layoutLabels,
  nextAfter,
  parseAsnRange,
  parseQrPayload,
  sheetFits,
  sheetPreset,
  SHEET_PRESETS,
} from './labels'
import { qrMatrix } from './qr'

describe('parseAsnRange', () => {
  it('reads single numbers, ranges and lists', () => {
    expect(parseAsnRange('5').asns).toEqual([5])
    expect(parseAsnRange('1-4').asns).toEqual([1, 2, 3, 4])
    expect(parseAsnRange('10, 1-3 ; 3 7').asns).toEqual([1, 2, 3, 7, 10])
  })

  it('reports problems with a code', () => {
    expect(parseAsnRange('  ').error).toBe('empty')
    expect(parseAsnRange('abc').error).toBe('invalid')
    expect(parseAsnRange('0-3').error).toBe('invalid')
    expect(parseAsnRange('9-3').error).toBe('invalid')
    expect(parseAsnRange('1-100', 50).error).toBe('tooMany')
  })

  it('round trips through formatAsnRange', () => {
    expect(formatAsnRange([1, 2, 3, 7, 9, 10])).toBe('1-3, 7, 9-10')
    expect(parseAsnRange(formatAsnRange([4, 5, 6, 20])).asns).toEqual([4, 5, 6, 20])
    expect(formatAsnRange([])).toBe('')
  })
})

describe('sheet presets', () => {
  it('fit on their paper and have the right label counts', () => {
    for (const p of SHEET_PRESETS) expect(sheetFits(p), p.id).toBe(true)
    const counts = Object.fromEntries(SHEET_PRESETS.map((p) => [p.id, p.columns * p.rows]))
    expect(counts).toMatchObject({ avery5160: 30, l7160: 21, l4731: 189 })
  })

  it('falls back to the first preset for unknown ids', () => {
    expect(sheetPreset('nope').id).toBe('avery5160')
    expect(sheetPreset('l7160').paper).toBe('a4')
  })
})

describe('layoutLabels', () => {
  it('places labels row by row at the sheet pitch', () => {
    const p = sheetPreset('l7160')
    const { pages, perPage } = layoutLabels(p, [1, 2, 3, 4])
    expect(perPage).toBe(21)
    expect(pages).toHaveLength(1)
    const [a, b, , d] = pages[0]!.cells
    expect(a).toMatchObject({ asn: 1, x: 7.21, y: 15.15, width: 63.5, height: 38.1 })
    expect(b!.x).toBeCloseTo(7.21 + 63.5 + 2.54, 3)
    expect(d).toMatchObject({ asn: 4, x: 7.21 })
    expect(d!.y).toBeCloseTo(15.15 + 38.1, 3)
  })

  it('starts a new page when a sheet is full', () => {
    const { pages } = layoutLabels(sheetPreset('avery5160'), Array.from({ length: 31 }, (_, i) => i + 1))
    expect(pages.map((pg) => pg.cells.length)).toEqual([30, 1])
    expect(pages[1]!.cells[0]).toMatchObject({ asn: 31 })
    expect(pages[1]!.index).toBe(1)
  })

  it('can skip positions on a partly used sheet', () => {
    const { pages } = layoutLabels(sheetPreset('avery5160'), [1, 2], 4)
    expect(pages[0]!.cells.map((c) => c.asn)).toEqual([null, null, null, null, 1, 2])
    // 4th position is the second row's first column.
    expect(pages[0]!.cells[4]!.y).toBeCloseTo(0.5 * 25.4 + 25.4, 3)
    // Absurd skips are clamped to one sheet.
    expect(layoutLabels(sheetPreset('avery5160'), [1], 999).pages[0]!.cells.filter((c) => c.asn === null)).toHaveLength(29)
  })

  it('keeps every label inside the paper', () => {
    for (const p of SHEET_PRESETS) {
      const { pages } = layoutLabels(p, Array.from({ length: p.columns * p.rows }, (_, i) => i + 1))
      for (const c of pages[0]!.cells) {
        expect(c.x + c.width).toBeLessThanOrEqual(p.pageWidth + 0.01)
        expect(c.y + c.height).toBeLessThanOrEqual(p.pageHeight + 0.01)
      }
    }
  })

  it('returns no pages for an empty list', () => {
    expect(layoutLabels(sheetPreset('plain'), []).pages).toEqual([])
  })
})

describe('labelBox', () => {
  it('puts the number beside the QR on wide labels', () => {
    const b = labelBox(66.675, 25.4)
    expect(b.side).toBe(true)
    expect(b.qr).toBeLessThanOrEqual(25.4 - 2)
    expect(b.textX).toBeGreaterThan(b.qr)
  })

  it('stacks the number under the QR on tall or small labels', () => {
    const b = labelBox(25.4, 10)
    expect(b.side).toBe(true)
    const sq = labelBox(45, 30)
    expect(sq.side).toBe(false)
    expect(sq.qr + sq.textHeight).toBeLessThanOrEqual(30)
  })
})

describe('QR payloads', () => {
  it('builds links that end in /asn/<n>', () => {
    expect(asnPayload(42)).toBe('/asn/42')
    expect(asnPayload(42, 'https://crate.home/', '/crate/')).toBe('https://crate.home/crate/asn/42')
  })

  it('parses what the server prints and reads', () => {
    expect(parseQrPayload('/asn/42')).toEqual({ kind: 'asn', asn: 42 })
    expect(parseQrPayload('https://crate.home/sub/asn/7/')).toEqual({ kind: 'asn', asn: 7 })
    expect(parseQrPayload('ASN-15')).toEqual({ kind: 'asn', asn: 15 })
    expect(parseQrPayload('CRATE-ASN 9')).toEqual({ kind: 'asn', asn: 9 })
    expect(parseQrPayload('/asn/0')).toEqual({ kind: 'unknown' })
    expect(parseQrPayload('https://example.com/other')).toEqual({ kind: 'unknown' })
  })

  it('recognises cover sheets and separators', () => {
    expect(parseQrPayload('CRATE-COVER:abc123')).toEqual({ kind: 'cover', token: 'abc123' })
    expect(parseQrPayload(' crate-cover:xyz ')).toEqual({ kind: 'cover', token: 'xyz' })
    expect(parseQrPayload('CRATE-COVER:')).toEqual({ kind: 'unknown' })
    expect(parseQrPayload('PATCHT')).toEqual({ kind: 'split' })
    expect(parseQrPayload('crate-split')).toEqual({ kind: 'split' })
  })

  it('suggests the next number after the highest', () => {
    expect(nextAfter([])).toBe(1)
    expect(nextAfter([3, 9, 4])).toBe(10)
  })
})

describe('qrMatrix', () => {
  it('encodes text into a square module grid', () => {
    const q = qrMatrix('/asn/12345')
    expect(q.size).toBeGreaterThanOrEqual(21)
    expect((q.size - 21) % 4).toBe(0)
    expect(q.path.startsWith('M')).toBe(true)
    // The three finder patterns start with a dark corner module.
    expect(q.path).toContain('M0 0h7')
    expect(qrMatrix('/asn/12345').path).toBe(q.path)
    expect(qrMatrix('CRATE-COVER:' + 'x'.repeat(100)).size).toBeGreaterThan(q.size)
  })
})
