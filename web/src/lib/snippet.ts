export interface SnippetSegment {
  text: string
  highlight: boolean
}

const ENTITIES: Record<string, string> = {
  amp: '&',
  lt: '<',
  gt: '>',
  quot: '"',
  apos: "'",
  nbsp: '\u00a0',
}

export function decodeEntities(s: string): string {
  return s.replace(/&(#x[0-9a-f]+|#\d+|[a-z]+);/gi, (match, body: string) => {
    if (body[0] === '#') {
      const code = body[1] === 'x' || body[1] === 'X' ? parseInt(body.slice(2), 16) : parseInt(body.slice(1), 10)
      return Number.isFinite(code) && code > 0 && code < 0x110000 ? String.fromCodePoint(code) : match
    }
    return ENTITIES[body.toLowerCase()] ?? match
  })
}

/**
 * Turns a server snippet (HTML-escaped text with <mark> tags) into plain-text
 * segments. Rendering the segments as text nodes means nothing in the snippet is
 * ever interpreted as HTML, even if the server misbehaves.
 */
export function parseSnippet(snippet: string): SnippetSegment[] {
  const segments: SnippetSegment[] = []
  const parts = snippet.split(/(<\/?mark>)/i)
  let highlight = false
  for (const part of parts) {
    const lower = part.toLowerCase()
    if (lower === '<mark>') {
      highlight = true
      continue
    }
    if (lower === '</mark>') {
      highlight = false
      continue
    }
    if (!part) continue
    const text = decodeEntities(part)
    const last = segments[segments.length - 1]
    if (last && last.highlight === highlight) last.text += text
    else segments.push({ text, highlight })
  }
  return segments
}
