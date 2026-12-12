import { describe, expect, it } from 'vitest'
import { assembleGraph, capGraph, componentIndex, layoutClusters, parseScore, starGraph, type SimNode } from './graph-view'

function node(id: string, title = id): SimNode {
  return { id, title, folderId: null }
}

describe('componentIndex', () => {
  it('gives connected nodes the same component and isolates their own', () => {
    const nodes = [node('a'), node('b'), node('c')]
    const map = componentIndex(nodes, [{ source: 'a', target: 'b', score: 0.5 }])
    expect(map.get('a')).toBe(map.get('b'))
    expect(map.get('c')).not.toBe(map.get('a'))
  })
})

describe('capGraph', () => {
  it('keeps the focus node even when it has no edges', () => {
    const nodes = [node('focus', 'Focus'), node('a'), node('b'), node('c')]
    const edges = [
      { source: 'a', target: 'b', score: 0.9 },
      { source: 'b', target: 'c', score: 0.8 },
    ]
    const capped = capGraph(nodes, edges, 2, 'focus')
    expect(capped.truncated).toBe(true)
    expect(capped.nodes.map((item) => item.id)).toContain('focus')
    expect(capped.nodes).toHaveLength(2)
    expect(capped.edges.every((edge) => capped.nodes.some((item) => item.id === edge.source))).toBe(true)
  })

  it('does not flag a graph that already fits', () => {
    expect(capGraph([node('a')], [], 400).truncated).toBe(false)
  })
})

describe('assembleGraph', () => {
  const source = {
    nodes: [node('focus'), node('near'), node('far'), node('other')],
    edges: [
      { source: 'focus', target: 'near', score: 0.8 },
      { source: 'focus', target: 'far', score: 0.1 },
      { source: 'other', target: 'far', score: 0.9 },
    ],
  }

  it('drops edges under the slider and keeps the focus neighborhood', () => {
    const graph = assembleGraph({ mode: 'neighborhood', focusId: 'focus', minScore: 0.5, source })
    expect(graph.nodes.map((item) => item.id).sort()).toEqual(['focus', 'near'])
    expect(graph.edges).toHaveLength(1)
  })

  it('restricts explore mode to the current result set', () => {
    const graph = assembleGraph({
      mode: 'explore',
      minScore: 0,
      source,
      restrictTo: new Set(['other', 'far']),
    })
    expect(graph.nodes.map((item) => item.id).sort()).toEqual(['far', 'other'])
    expect(graph.edges).toHaveLength(1)
  })

  it('reports truncation from the server even when the client cap is not hit', () => {
    const graph = assembleGraph({ mode: 'explore', minScore: 0, source: { ...source, truncated: true } })
    expect(graph.truncated).toBe(true)
  })
})

describe('layoutClusters', () => {
  it('puts the focus node at the center of its circle and shares a color', () => {
    const nodes = [node('focus'), node('a'), node('b')]
    const laid = layoutClusters(nodes, [
      { source: 'focus', target: 'a', score: 1 },
      { source: 'focus', target: 'b', score: 1 },
    ], ['#111'], 'focus')
    const focus = laid.find((item) => item.id === 'focus')
    expect(focus).toMatchObject({ x: 0, y: 0, color: '#111', component: 0 })
    expect(new Set(laid.map((item) => item.color))).toEqual(new Set(['#111']))
    expect(laid).toHaveLength(3)
  })
})

describe('helpers', () => {
  it('parses the similarity slider and builds a star', () => {
    expect(parseScore(undefined)).toBe(0.2)
    expect(parseScore('2')).toBe(1)
    expect(parseScore('nope', 0.4)).toBe(0.4)
    const star = starGraph(node('focus'), [{ node: node('a'), score: 0.5 }, { node: node('focus'), score: 1 }])
    expect(star.nodes.map((item) => item.id)).toEqual(['focus', 'a'])
    expect(star.edges).toEqual([{ source: 'focus', target: 'a', score: 0.5 }])
  })
})
