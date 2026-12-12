/** Word-level text diff (Myers' shortest edit script, an LCS algorithm). */

export type DiffType = 'equal' | 'add' | 'del'

export interface DiffChunk {
  type: DiffType
  /** Words joined by spaces; a "\n" token is kept as a line break. */
  text: string
}

export interface DiffStats {
  added: number
  removed: number
  unchanged: number
}

/** Edit distance above which the middle of the text is replaced wholesale. */
const MAX_EDITS = 2000

const NEWLINE = '\n'

/** Words, with each run of whitespace that holds a line break kept as one token. */
export function tokenize(text: string): string[] {
  const out: string[] = []
  const re = /(\S+)|(\s+)/g
  for (let m = re.exec(text); m; m = re.exec(text)) {
    if (m[1]) out.push(m[1])
    else if (m[2]?.includes('\n') && out[out.length - 1] !== NEWLINE) out.push(NEWLINE)
  }
  return out
}

interface Op {
  type: DiffType
  token: string
}

/** The shortest edit script between two token lists. */
export function diffTokens(a: string[], b: string[], maxEdits = MAX_EDITS): Op[] {
  let start = 0
  while (start < a.length && start < b.length && a[start] === b[start]) start++
  let endA = a.length
  let endB = b.length
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--
    endB--
  }
  const head: Op[] = a.slice(0, start).map((token) => ({ type: 'equal', token }))
  const tail: Op[] = a.slice(endA).map((token) => ({ type: 'equal', token }))
  const middle = myers(a.slice(start, endA), b.slice(start, endB), maxEdits)
  return [...head, ...middle, ...tail]
}

function myers(a: string[], b: string[], maxEdits: number): Op[] {
  const n = a.length
  const m = b.length
  if (n === 0) return b.map((token) => ({ type: 'add', token }))
  if (m === 0) return a.map((token) => ({ type: 'del', token }))

  const limit = Math.min(n + m, maxEdits)
  const off = limit + 1
  const v = new Int32Array(2 * limit + 3)
  // trace[d] holds the furthest-reaching x per diagonal before round d, for
  // diagonals -d-1..d+1 (index k + d + 1).
  const trace: Int32Array[] = []
  let found = -1
  for (let d = 0; d <= limit && found < 0; d++) {
    trace.push(v.slice(off - d - 1, off + d + 2))
    for (let k = -d; k <= d; k += 2) {
      let x = k === -d || (k !== d && (v[off + k - 1] ?? 0) < (v[off + k + 1] ?? 0)) ? (v[off + k + 1] ?? 0) : (v[off + k - 1] ?? 0) + 1
      let y = x - k
      while (x < n && y < m && a[x] === b[y]) {
        x++
        y++
      }
      v[off + k] = x
      if (x >= n && y >= m) {
        found = d
        break
      }
    }
  }
  if (found < 0) {
    // Too different to align cheaply: show the whole middle as replaced.
    return [...a.map((token): Op => ({ type: 'del', token })), ...b.map((token): Op => ({ type: 'add', token }))]
  }

  const ops: Op[] = []
  let x = n
  let y = m
  for (let d = found; d >= 0; d--) {
    const prev = trace[d]!
    const at = (k: number) => prev[k + d + 1] ?? 0
    const k = x - y
    const prevK = k === -d || (k !== d && at(k - 1) < at(k + 1)) ? k + 1 : k - 1
    const prevX = at(prevK)
    const prevY = prevX - prevK
    while (x > prevX && y > prevY) {
      ops.push({ type: 'equal', token: a[x - 1]! })
      x--
      y--
    }
    if (d > 0) {
      if (x === prevX) {
        ops.push({ type: 'add', token: b[y - 1]! })
        y--
      } else {
        ops.push({ type: 'del', token: a[x - 1]! })
        x--
      }
    }
  }
  return ops.reverse()
}

function join(tokens: string[]): string {
  let out = ''
  for (const t of tokens) {
    if (t === NEWLINE) out += NEWLINE
    else out += out === '' || out.endsWith(NEWLINE) ? t : ` ${t}`
  }
  return out
}

/** Diffs two texts word by word and merges neighbouring words of one type. */
export function diffWords(before: string, after: string, maxEdits = MAX_EDITS): DiffChunk[] {
  const ops = diffTokens(tokenize(before), tokenize(after), maxEdits)
  const chunks: { type: DiffType; tokens: string[] }[] = []
  for (const op of ops) {
    const last = chunks[chunks.length - 1]
    if (last && last.type === op.type) last.tokens.push(op.token)
    else chunks.push({ type: op.type, tokens: [op.token] })
  }
  return chunks.map((c) => ({ type: c.type, text: join(c.tokens) }))
}

/** Counts words (line breaks do not count). */
export function diffStats(chunks: DiffChunk[]): DiffStats {
  const s: DiffStats = { added: 0, removed: 0, unchanged: 0 }
  for (const c of chunks) {
    const words = c.text.split(/\s+/).filter(Boolean).length
    if (c.type === 'add') s.added += words
    else if (c.type === 'del') s.removed += words
    else s.unchanged += words
  }
  return s
}
