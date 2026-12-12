import { describe, expect, it } from 'vitest'
import type { Folder } from '@/api/types'
import { buildFolderTree, childFolders, descendantIds, flattenTree, folderAncestors, folderLabel } from './folder-tree'

const f = (id: number, name: string, parentId: number | null): Folder => ({
  id: String(id),
  name,
  parentId: parentId === null ? null : String(parentId),
  path: '',
  documentCount: 0,
  createdAt: '2025-01-01T00:00:00Z',
})

const folders = [
  f(1, 'Taxes', null),
  f(2, '2025', 1),
  f(3, '2024', 1),
  f(4, 'Home', null),
  f(5, 'Insurance', 4),
  f(6, 'Car', 5),
  f(7, 'Orphan', 99),
  f(10, 'Q10', 2),
  f(11, 'Q2', 2),
]

describe('folder tree', () => {
  it('builds a sorted tree with depths and treats orphans as roots', () => {
    const tree = buildFolderTree(folders)
    expect(tree.map((n) => n.name)).toEqual(['Home', 'Orphan', 'Taxes'])
    const taxes = tree[2]!
    expect(taxes.children.map((n) => n.name)).toEqual(['2024', '2025'])
    expect(taxes.children[1]!.children.map((n) => [n.name, n.depth])).toEqual([
      ['Q2', 2],
      ['Q10', 2],
    ])
  })

  it('flattens in display order', () => {
    expect(flattenTree(buildFolderTree(folders)).map((n) => Number(n.id))).toEqual([4, 5, 6, 7, 1, 3, 2, 11, 10])
  })

  it('finds ancestors, labels, children and descendants', () => {
    expect(folderAncestors(folders, '6').map((x) => x.name)).toEqual(['Home', 'Insurance', 'Car'])
    expect(folderAncestors(folders, null)).toEqual([])
    expect(folderLabel(folders, '11')).toBe('Taxes / 2025 / Q2')
    expect(childFolders(folders, null).map((x) => x.id)).toEqual(['4', '1'])
    expect([...descendantIds(folders, '1')].map(Number).sort((a, b) => a - b)).toEqual([2, 3, 10, 11])
  })

  it('survives cycles', () => {
    const cyclic = [f(1, 'A', 2), f(2, 'B', 1)]
    expect(folderAncestors(cyclic, '1').map((x) => x.id)).toEqual(['2', '1'])
    expect([...descendantIds(cyclic, '1')].sort()).toEqual(['1', '2'])
  })
})
