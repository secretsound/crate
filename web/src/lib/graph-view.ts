/** Hard cap so the WebGL view stays responsive. */
export const GRAPH_NODE_CAP = 400

export interface SimNode {
  id: string
  title: string
  folderId: string | null
}

export interface SimEdge {
  source: string
  target: string
  score: number
}

export interface GraphSource {
  nodes: SimNode[]
  edges: SimEdge[]
  truncated?: boolean
}

export interface LaidOutNode extends SimNode {
  x: number
  y: number
  color: string
  size: number
  component: number
}

export function parseGraphMode(raw: string | undefined): 'neighborhood' | 'explore' {
  return raw === 'neighborhood' ? 'neighborhood' : 'explore'
}

export function parseScore(raw: string | undefined, fallback = 0.2): number {
  if (raw === undefined || raw === '') return fallback
  const value = Number(raw)
  if (!Number.isFinite(value)) return fallback
  return Math.min(1, Math.max(0, value))
}

export function starGraph(focus: SimNode, items: readonly { node: SimNode; score: number }[]): GraphSource {
  const nodes: SimNode[] = [focus]
  const edges: SimEdge[] = []
  const seen = new Set([focus.id])
  for (const item of items) {
    if (seen.has(item.node.id)) continue
    seen.add(item.node.id)
    nodes.push(item.node)
    edges.push({ source: focus.id, target: item.node.id, score: item.score })
  }
  return { nodes, edges }
}

/** Union-find over the given nodes. Isolated nodes are their own component. */
export function componentIndex(nodes: readonly { id: string }[], edges: readonly SimEdge[]): Map<string, number> {
  const parent = new Map<string, string>()
  const find = (id: string): string => {
    let current = parent.get(id) ?? id
    while (current !== (parent.get(current) ?? current)) current = parent.get(current) ?? current
    // Path compression.
    let cursor = id
    while (cursor !== current) {
      const next = parent.get(cursor) ?? cursor
      parent.set(cursor, current)
      cursor = next
    }
    return current
  }
  const union = (a: string, b: string) => {
    const ra = find(a)
    const rb = find(b)
    if (ra !== rb) parent.set(ra, rb)
  }
  for (const node of nodes) parent.set(node.id, node.id)
  const ids = new Set(nodes.map((node) => node.id))
  for (const edge of edges) {
    if (ids.has(edge.source) && ids.has(edge.target)) union(edge.source, edge.target)
  }
  const groups = new Map<string, string[]>()
  for (const node of nodes) {
    const root = find(node.id)
    const list = groups.get(root)
    if (list) list.push(node.id)
    else groups.set(root, [node.id])
  }
  const ordered = [...groups.entries()].sort((a, b) => b[1].length - a[1].length || a[0].localeCompare(b[0]))
  const out = new Map<string, number>()
  ordered.forEach(([, members], index) => {
    for (const id of members) out.set(id, index)
  })
  return out
}

export function filterEdges(edges: readonly SimEdge[], minScore: number): SimEdge[] {
  return edges.filter((edge) => edge.score >= minScore && edge.source !== edge.target)
}

/** Keep the focus node and everything reachable from it. */
export function neighborhoodOf(focusId: string, nodes: readonly SimNode[], edges: readonly SimEdge[]): { nodes: SimNode[]; edges: SimEdge[] } {
  const ids = new Set(nodes.map((node) => node.id))
  if (!ids.has(focusId)) return { nodes: [], edges: [] }
  const keep = new Set<string>([focusId])
  let grew = true
  while (grew) {
    grew = false
    for (const edge of edges) {
      if (!ids.has(edge.source) || !ids.has(edge.target)) continue
      if (keep.has(edge.source) && !keep.has(edge.target)) {
        keep.add(edge.target)
        grew = true
      } else if (keep.has(edge.target) && !keep.has(edge.source)) {
        keep.add(edge.source)
        grew = true
      }
    }
  }
  return {
    nodes: nodes.filter((node) => keep.has(node.id)),
    edges: edges.filter((edge) => keep.has(edge.source) && keep.has(edge.target)),
  }
}

/** Keep the highest-scoring nodes, always including the focus. */
export function capGraph(
  nodes: readonly SimNode[],
  edges: readonly SimEdge[],
  limit = GRAPH_NODE_CAP,
  focusId?: string,
): { nodes: SimNode[]; edges: SimEdge[]; truncated: boolean } {
  const present = new Set(nodes.map((node) => node.id))
  const linked = edges.filter((edge) => present.has(edge.source) && present.has(edge.target))
  if (nodes.length <= limit) return { nodes: [...nodes], edges: linked, truncated: false }
  const score = new Map(nodes.map((node) => [node.id, 0]))
  for (const edge of linked) {
    score.set(edge.source, Math.max(score.get(edge.source) ?? 0, edge.score))
    score.set(edge.target, Math.max(score.get(edge.target) ?? 0, edge.score))
  }
  if (focusId && score.has(focusId)) score.set(focusId, Number.POSITIVE_INFINITY)
  const ranked = [...nodes].sort(
    (a, b) => (score.get(b.id) ?? 0) - (score.get(a.id) ?? 0) || a.title.localeCompare(b.title) || a.id.localeCompare(b.id),
  )
  const keep = new Set(ranked.slice(0, limit).map((node) => node.id))
  return {
    nodes: nodes.filter((node) => keep.has(node.id)),
    edges: linked.filter((edge) => keep.has(edge.source) && keep.has(edge.target)),
    truncated: true,
  }
}

export function assembleGraph(opts: {
  mode: 'neighborhood' | 'explore'
  focusId?: string
  minScore: number
  source: GraphSource | null
  restrictTo?: ReadonlySet<string> | null
  cap?: number
}): { nodes: SimNode[]; edges: SimEdge[]; truncated: boolean } {
  const cap = opts.cap ?? GRAPH_NODE_CAP
  const source = opts.source ?? { nodes: [], edges: [] }
  let nodes = source.nodes
  if (opts.restrictTo) {
    const allow = opts.restrictTo
    nodes = nodes.filter((node) => allow.has(node.id) || node.id === opts.focusId)
  }
  let edges = filterEdges(source.edges, opts.minScore)
  if (opts.mode === 'neighborhood' && opts.focusId) {
    const near = neighborhoodOf(opts.focusId, nodes, edges)
    nodes = near.nodes
    edges = near.edges
  }
  const capped = capGraph(nodes, edges, cap, opts.focusId)
  return { ...capped, truncated: capped.truncated || !!source.truncated }
}

const FALLBACK_COLORS = ['#6366f1', '#14b8a6', '#f97316', '#3b82f6', '#a855f7', '#22c55e', '#ec4899', '#eab308', '#64748b', '#ef4444']

/** Circle each connected component and pack the circles so a large cluster doesn't shove the rest off screen. */
export function layoutClusters(
  nodes: readonly SimNode[],
  edges: readonly SimEdge[],
  colors: readonly string[] = FALLBACK_COLORS,
  focusId?: string,
): LaidOutNode[] {
  const palette = colors.length ? colors : FALLBACK_COLORS
  const components = componentIndex(nodes, edges)
  const groups = new Map<number, SimNode[]>()
  for (const node of nodes) {
    const index = components.get(node.id) ?? 0
    const list = groups.get(index)
    if (list) list.push(node)
    else groups.set(index, [node])
  }
  const ringRadius = (count: number) => (count <= 1 ? 0 : Math.max(4, count * 0.65))
  const clusters = [...groups.entries()].map(([component, members]) => {
    const sorted = [...members].sort((a, b) => a.title.localeCompare(b.title) || a.id.localeCompare(b.id))
    const hasFocus = !!focusId && sorted.some((node) => node.id === focusId)
    const ring = hasFocus ? sorted.length - 1 : sorted.length
    return { component, members: sorted, radius: Math.max(ringRadius(ring), 2.4) }
  })
  clusters.sort(
    (a, b) => b.members.length - a.members.length || (a.members[0]?.title ?? '').localeCompare(b.members[0]?.title ?? ''),
  )
  const centers: { x: number; y: number; r: number }[] = []
  const placed: LaidOutNode[] = []
  const degree = new Map<string, number>()
  for (const edge of edges) {
    degree.set(edge.source, (degree.get(edge.source) ?? 0) + 1)
    degree.set(edge.target, (degree.get(edge.target) ?? 0) + 1)
  }
  const golden = Math.PI * (3 - Math.sqrt(5))
  for (const cluster of clusters) {
    let cx = 0
    let cy = 0
    if (centers.length) {
      for (let step = 0; step < 280; step++) {
        const reach = (centers[0]?.r ?? 0) + cluster.radius + 6 + step * 1.35
        const angle = step * golden
        cx = Math.cos(angle) * reach
        cy = Math.sin(angle) * reach
        const clear = centers.every((center) => Math.hypot(center.x - cx, center.y - cy) >= center.r + cluster.radius + 3)
        if (clear) break
      }
    }
    centers.push({ x: cx, y: cy, r: cluster.radius })
    const color = palette[cluster.component % palette.length] ?? palette[0]!
    const focusHere = focusId ? cluster.members.find((node) => node.id === focusId) : undefined
    const ring = focusHere ? cluster.members.filter((node) => node.id !== focusId) : cluster.members
    if (focusHere) {
      placed.push({ ...focusHere, x: cx, y: cy, color, size: 12, component: cluster.component })
    }
    const radius = ringRadius(ring.length)
    ring.forEach((node, index) => {
      const angle = (Math.PI * 2 * index) / Math.max(1, ring.length) - Math.PI / 2
      const alone = !focusHere && ring.length === 1
      placed.push({
        ...node,
        x: alone ? cx : cx + Math.cos(angle) * radius,
        y: alone ? cy : cy + Math.sin(angle) * radius,
        color,
        size: Math.min(11, 5 + Math.sqrt(degree.get(node.id) ?? 0) * 1.2),
        component: cluster.component,
      })
    })
  }
  return placed
}
