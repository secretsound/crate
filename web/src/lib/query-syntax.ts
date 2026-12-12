/**
 * Search filter syntax, shared by the search page and the server:
 *   tag:tax from:"Northwind Bank" type:invoice folder:Taxes after:2025 before:2026-06 "policy number"
 */

export const FILTER_KEYS = ['tag', 'from', 'type', 'folder', 'after', 'before'] as const
export type FilterKey = (typeof FILTER_KEYS)[number]

const ALIASES: Record<string, FilterKey> = {
  tag: 'tag',
  tags: 'tag',
  from: 'from',
  correspondent: 'from',
  type: 'type',
  kind: 'type',
  folder: 'folder',
  in: 'folder',
  after: 'after',
  before: 'before',
}

export interface QueryFilter {
  key: FilterKey
  value: string
  negated: boolean
}

export interface ParsedQuery {
  /** Free-text terms; quoted phrases keep their quotes. */
  terms: string[]
  filters: QueryFilter[]
}

interface Token {
  raw: string
  negated: boolean
  key?: string
  value: string
  quoted: boolean
}

function tokenize(input: string): Token[] {
  const tokens: Token[] = []
  let i = 0
  const n = input.length
  while (i < n) {
    while (i < n && /\s/.test(input[i]!)) i++
    if (i >= n) break
    const start = i
    let negated = false
    if (input[i] === '-' && i + 1 < n && !/\s/.test(input[i + 1]!)) {
      negated = true
      i++
    }
    let key: string | undefined
    const keyMatch = /^([a-zA-Z]+):/.exec(input.slice(i))
    if (keyMatch && ALIASES[keyMatch[1]!.toLowerCase()]) {
      key = keyMatch[1]!.toLowerCase()
      i += keyMatch[0].length
    }
    let value = ''
    let quoted = false
    if (input[i] === '"') {
      quoted = true
      i++
      while (i < n && input[i] !== '"') value += input[i++]
      if (i < n) i++ // closing quote
    } else {
      while (i < n && !/\s/.test(input[i]!)) value += input[i++]
    }
    tokens.push({ raw: input.slice(start, i), negated, key, value, quoted })
  }
  return tokens
}

export function parseQuery(input: string): ParsedQuery {
  const terms: string[] = []
  const filters: QueryFilter[] = []
  for (const t of tokenize(input)) {
    if (t.key) {
      if (!t.value) continue
      filters.push({ key: ALIASES[t.key]!, value: t.value, negated: t.negated })
    } else if (t.value) {
      const term = t.quoted ? `"${t.value}"` : t.value
      terms.push(t.negated ? `-${term}` : term)
    }
  }
  return { terms, filters }
}

export function quoteValue(value: string): string {
  return /[\s"]/.test(value) || value === '' ? `"${value.replace(/"/g, '')}"` : value
}

export function formatFilter(f: QueryFilter): string {
  return `${f.negated ? '-' : ''}${f.key}:${quoteValue(f.value)}`
}

export function serializeQuery(q: ParsedQuery): string {
  return [...q.filters.map(formatFilter), ...q.terms].join(' ').trim()
}

const sameValue = (a: string, b: string) => a.localeCompare(b, undefined, { sensitivity: 'accent' }) === 0

export function hasFilter(input: string, key: FilterKey, value?: string): boolean {
  return parseQuery(input).filters.some((f) => f.key === key && (value === undefined || sameValue(f.value, value)))
}

/** Adds a filter (no-op if already present). `after`/`before` replace an existing value. */
export function addFilter(input: string, key: FilterKey, value: string, negated = false): string {
  const parsed = parseQuery(input)
  if (key === 'after' || key === 'before') {
    parsed.filters = parsed.filters.filter((f) => f.key !== key)
  } else if (parsed.filters.some((f) => f.key === key && sameValue(f.value, value) && f.negated === negated)) {
    return input
  }
  parsed.filters.push({ key, value, negated })
  return serializeQuery(parsed)
}

export function removeFilter(input: string, key: FilterKey, value?: string): string {
  const parsed = parseQuery(input)
  parsed.filters = parsed.filters.filter((f) => !(f.key === key && (value === undefined || sameValue(f.value, value))))
  return serializeQuery(parsed)
}

export function toggleFilter(input: string, key: FilterKey, value: string): string {
  return hasFilter(input, key, value) ? removeFilter(input, key, value) : addFilter(input, key, value)
}

/** Free text without filters, e.g. for highlighting. */
export function freeText(input: string): string {
  return parseQuery(input).terms.join(' ')
}

/** Returns the partially typed filter key at the cursor, for autocomplete hints. */
export function activeFilterPrefix(input: string, cursor = input.length): { key: FilterKey; partial: string } | null {
  const before = input.slice(0, cursor)
  const m = /(?:^|\s)-?([a-zA-Z]+):("?)([^"\s]*)$/.exec(before)
  if (!m) return null
  const key = ALIASES[m[1]!.toLowerCase()]
  return key ? { key, partial: m[3] ?? '' } : null
}
