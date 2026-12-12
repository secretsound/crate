import type { Folder, ID } from '@/api/types'

export interface FolderNode extends Folder {
  children: FolderNode[]
  depth: number
}

const byName = (a: { name: string }, b: { name: string }) =>
  a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' })

/** Builds a sorted tree from the flat folder list. Orphans are treated as roots. */
export function buildFolderTree(folders: Folder[]): FolderNode[] {
  const nodes = new Map<ID, FolderNode>()
  for (const f of folders) nodes.set(f.id, { ...f, children: [], depth: 0 })
  const roots: FolderNode[] = []
  for (const node of nodes.values()) {
    const parent = node.parentId ? nodes.get(node.parentId) : undefined
    if (parent) parent.children.push(node)
    else roots.push(node)
  }
  const finalize = (list: FolderNode[], depth: number) => {
    list.sort(byName)
    for (const n of list) {
      n.depth = depth
      finalize(n.children, depth + 1)
    }
  }
  finalize(roots, 0)
  return roots
}

/** Ancestors from root to the folder itself (inclusive). */
export function folderAncestors(folders: Folder[], id: ID | null | undefined): Folder[] {
  if (!id) return []
  const byId = new Map(folders.map((f) => [f.id, f]))
  const chain: Folder[] = []
  const seen = new Set<ID>()
  let cur = byId.get(id)
  while (cur && !seen.has(cur.id)) {
    seen.add(cur.id)
    chain.unshift(cur)
    cur = cur.parentId ? byId.get(cur.parentId) : undefined
  }
  return chain
}

export function childFolders(folders: Folder[], parentId: ID | null): Folder[] {
  return folders.filter((f) => (f.parentId ?? null) === parentId).sort(byName)
}

/** All descendant ids of a folder (excluding itself). */
export function descendantIds(folders: Folder[], id: ID): Set<ID> {
  const out = new Set<ID>()
  const stack = [id]
  while (stack.length) {
    const cur = stack.pop()!
    for (const f of folders) {
      if (f.parentId === cur && !out.has(f.id)) {
        out.add(f.id)
        stack.push(f.id)
      }
    }
  }
  return out
}

/** Flattened tree in display order (for pickers). */
export function flattenTree(nodes: FolderNode[]): FolderNode[] {
  const out: FolderNode[] = []
  const walk = (list: FolderNode[]) => {
    for (const n of list) {
      out.push(n)
      walk(n.children)
    }
  }
  walk(nodes)
  return out
}

export function folderLabel(folders: Folder[], id: ID): string {
  return folderAncestors(folders, id)
    .map((f) => f.name)
    .join(' / ')
}
