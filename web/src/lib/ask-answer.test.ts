import { describe, expect, it } from 'vitest'
import { conversationDocs, parseAnswer, passagePreview } from './ask-answer'

describe('parseAnswer', () => {
  it('turns bold, lists and citation numbers into blocks', () => {
    const blocks = parseAnswer(
      [
        'Based on the records, here is what is on file:',
        '',
        '**Nova** — spayed female [5]',
        '- **Weight:** 10.64 lb, up from 9.96 lb [5]',
        '- Exam was straightforward [3]',
        '',
        '**Spruce** is a neutered male [6]',
      ].join('\n'),
    )
    expect(blocks.map((b) => b.type)).toEqual(['p', 'p', 'ul', 'p'])
    const nova = blocks[1]
    expect(nova).toMatchObject({
      type: 'p',
      inlines: [
        { type: 'strong', text: 'Nova' },
        { type: 'text', text: ' — spayed female ' },
        { type: 'cite', n: 5 },
      ],
    })
    const list = blocks[2]
    if (list?.type !== 'ul') throw new Error('expected a list')
    expect(list.items[0]).toEqual([
      { type: 'strong', text: 'Weight:' },
      { type: 'text', text: ' 10.64 lb, up from 9.96 lb ' },
      { type: 'cite', n: 5 },
    ])
    expect(list.items[1]?.[0]).toEqual({ type: 'text', text: 'Exam was straightforward ' })
  })

  it('leaves an unclosed bold marker as text', () => {
    expect(parseAnswer('A **broken line')).toEqual([{ type: 'p', inlines: [{ type: 'text', text: 'A **broken line' }] }])
  })
})

describe('conversationDocs', () => {
  it('keeps one row per document and collects pages', () => {
    const docs = conversationDocs([
      { citations: [{ documentId: 'a', title: 'Nova exam', page: 1, snippet: 'short' }] },
      {
        citations: [
          { documentId: 'a', title: 'Nova exam', page: 3, snippet: 'a longer passage from the same file' },
          { documentId: 'b', title: 'Spruce estimate', page: 2, snippet: 'estimate' },
        ],
      },
    ])
    expect(docs.map((d) => d.documentId)).toEqual(['a', 'b'])
    expect(docs[0]).toMatchObject({ pages: [1, 3], snippet: 'a longer passage from the same file' })
  })
})

describe('passagePreview', () => {
  it('collapses a wall of OCR into one short line', () => {
    const wall = 'Weight:   12.3 pounds\n\nTemp: 100.3   HR: 200bpm   '.repeat(8)
    const got = passagePreview(wall, 80)
    expect(got.truncated).toBe(true)
    expect(got.text.endsWith('…')).toBe(true)
    expect(got.text).not.toMatch(/\n/)
    expect(got.text.length).toBeLessThanOrEqual(81)
  })

  it('keeps a short passage whole', () => {
    expect(passagePreview('  Annual exam.  ')).toEqual({ text: 'Annual exam.', truncated: false })
  })
})
