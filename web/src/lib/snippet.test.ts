import { describe, expect, it } from 'vitest'
import { decodeEntities, parseSnippet } from './snippet'

describe('parseSnippet', () => {
  it('splits highlighted and plain segments', () => {
    expect(parseSnippet('Your <mark>invoice</mark> for <mark>March</mark>.')).toEqual([
      { text: 'Your ', highlight: false },
      { text: 'invoice', highlight: true },
      { text: ' for ', highlight: false },
      { text: 'March', highlight: true },
      { text: '.', highlight: false },
    ])
  })

  it('decodes entities into text instead of markup', () => {
    const segments = parseSnippet('&lt;script&gt;alert(1)&lt;/script&gt; <mark>A&amp;B</mark>')
    expect(segments).toEqual([
      { text: '<script>alert(1)</script> ', highlight: false },
      { text: 'A&B', highlight: true },
    ])
  })

  it('keeps raw tags other than <mark> as literal text', () => {
    expect(parseSnippet('<img src=x onerror=alert(1)>')).toEqual([{ text: '<img src=x onerror=alert(1)>', highlight: false }])
  })

  it('merges adjacent segments and handles empty input', () => {
    expect(parseSnippet('<mark>a</mark><mark>b</mark>')).toEqual([{ text: 'ab', highlight: true }])
    expect(parseSnippet('')).toEqual([])
  })
})

describe('decodeEntities', () => {
  it('decodes named and numeric entities', () => {
    expect(decodeEntities('&quot;caf&#233;&quot; &#x1F4C4; &apos;')).toBe('"café" 📄 \'')
  })

  it('leaves unknown or invalid entities untouched', () => {
    expect(decodeEntities('&bogus; &#0; &#xFFFFFFF;')).toBe('&bogus; &#0; &#xFFFFFFF;')
  })
})
