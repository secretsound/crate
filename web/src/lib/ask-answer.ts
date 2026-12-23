/** A piece of an answer: plain text, bold, or a citation number like [2]. */
export type Inline =
  | { type: 'text'; text: string }
  | { type: 'strong'; text: string }
  | { type: 'cite'; n: number }

export type Block = { type: 'p'; inlines: Inline[] } | { type: 'ul'; items: Inline[][] }

const CITE = /\[(\d{1,2})\]/g

/** Turns the model's markdown-ish reply into paragraphs and lists. HTML is never produced. */
export function parseAnswer(raw: string): Block[] {
  const lines = raw.replace(/\r\n/g, '\n').split('\n')
  const blocks: Block[] = []
  let list: Inline[][] | null = null
  const flushList = () => {
    if (list?.length) blocks.push({ type: 'ul', items: list })
    list = null
  }
  for (const line of lines) {
    const item = /^\s*[-*]\s+(.*)$/.exec(line)
    if (item) {
      list ??= []
      const inlines = parseInlines(item[1] ?? '')
      if (inlines.length) list.push(inlines)
      continue
    }
    flushList()
    if (!line.trim()) continue
    const inlines = parseInlines(line)
    if (inlines.length) blocks.push({ type: 'p', inlines })
  }
  flushList()
  return blocks
}

function parseInlines(s: string): Inline[] {
  const parts = s.split('**')
  // An odd count means every opening ** has a closing one. Otherwise keep the markers as text.
  if (parts.length % 2 !== 1) return cites(s, false)
  const out: Inline[] = []
  parts.forEach((part, i) => out.push(...cites(part, i % 2 === 1)))
  return out
}

function cites(part: string, strong: boolean): Inline[] {
  const out: Inline[] = []
  let last = 0
  for (const match of part.matchAll(CITE)) {
    const n = Number(match[1])
    const at = match.index ?? 0
    if (n < 1) continue
    if (at > last) push(out, part.slice(last, at), strong)
    out.push({ type: 'cite', n })
    last = at + match[0].length
  }
  if (last < part.length) push(out, part.slice(last), strong)
  return out
}

function push(out: Inline[], text: string, strong: boolean) {
  if (!text) return
  out.push(strong ? { type: 'strong', text } : { type: 'text', text })
}

export interface ConversationDoc {
  documentId: string
  title: string
  pages: number[]
  snippet: string
}

export interface CitedPassage {
  documentId: string
  title?: string
  page?: number | null
  snippet?: string
}

/** One row per document, in the order it first showed up in the conversation. */
export function conversationDocs(turns: { citations?: CitedPassage[] }[]): ConversationDoc[] {
  const docs = new Map<string, ConversationDoc>()
  for (const turn of turns) {
    for (const cite of turn.citations ?? []) {
      if (!cite.documentId) continue
      const page = typeof cite.page === 'number' && cite.page > 0 ? cite.page : null
      const snippet = cite.snippet?.trim() ?? ''
      const existing = docs.get(cite.documentId)
      if (!existing) {
        docs.set(cite.documentId, {
          documentId: cite.documentId,
          title: cite.title?.trim() ?? '',
          pages: page ? [page] : [],
          snippet,
        })
        continue
      }
      if (page && !existing.pages.includes(page)) existing.pages.push(page)
      if (!existing.title && cite.title) existing.title = cite.title.trim()
      if (snippet.length > existing.snippet.length) existing.snippet = snippet
    }
  }
  return [...docs.values()]
}

/** Collapses OCR whitespace. Long passages are cut on a word boundary. */
export function passagePreview(snippet: string, limit = 220): { text: string; truncated: boolean } {
  const clean = snippet.replace(/\s+/g, ' ').trim()
  if (clean.length <= limit) return { text: clean, truncated: false }
  const cut = clean.slice(0, limit)
  const at = cut.lastIndexOf(' ')
  return { text: `${at > 80 ? cut.slice(0, at) : cut}…`, truncated: true }
}
