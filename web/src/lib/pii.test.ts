import { describe, expect, it } from 'vitest'
import type { PiiFinding } from '@/api/smart'
import { boxesByPage, countByKind, redactRegions } from './pii'

const box = (x: number) => ({ x, y: 0.1, w: 0.2, h: 0.02 })
const findings: PiiFinding[] = [
  { kind: 'card', preview: '•••• 1111', page: 1, boxes: [box(0.1)] },
  { kind: 'email', preview: 'j•••@x.com', page: 2, boxes: [box(0.2), box(0.3)] },
  { kind: 'ssn', preview: '•••-••-6789', page: 0, boxes: [] },
  { kind: 'card', preview: '•••• 4444', page: 2, boxes: [box(0.5)] },
]

describe('pii helpers', () => {
  it('groups boxes by page and ignores text-only findings', () => {
    const by = boxesByPage(findings)
    expect(Object.keys(by)).toEqual(['1', '2'])
    expect(by[2]).toHaveLength(3)
  })

  it('builds redaction regions from positioned findings only', () => {
    const regions = redactRegions(findings)
    expect(regions).toHaveLength(4)
    expect(regions[0]).toEqual({ page: 1, x: 0.1, y: 0.1, w: 0.2, h: 0.02 })
    expect(redactRegions([findings[2]!])).toEqual([])
  })

  it('counts findings per kind in a stable order', () => {
    expect(countByKind(findings)).toEqual([
      { kind: 'ssn', n: 1 },
      { kind: 'card', n: 2 },
      { kind: 'email', n: 1 },
    ])
  })
})
