import { Car, PawPrint, User } from '@lucide/vue'
import { describe, expect, it } from 'vitest'
import type { Entity } from '@/api'
import { docEntityIds, entityIcon, entityOptions, hasAllEntities, isEntityType, parseEntityParams } from './entities'

describe('parseEntityParams', () => {
  it('merges repeated params, comma lists and the person alias', () => {
    expect(parseEntityParams(['a,b', 'c'], ['b', 'd'])).toEqual(['a', 'b', 'c', 'd'])
    expect(parseEntityParams([' a , ', ''])).toEqual(['a'])
    expect(parseEntityParams([])).toEqual([])
  })
})

describe('entity helpers', () => {
  it('picks an icon per type with a fallback', () => {
    expect(entityIcon('pet')).toBe(PawPrint)
    expect(entityIcon('vehicle')).toBe(Car)
    expect(entityIcon('nope')).toBe(User)
    expect(isEntityType('property')).toBe(true)
    expect(isEntityType('boat')).toBe(false)
  })

  it('reads entityIds, falling back to personIds', () => {
    expect(docEntityIds({ entityIds: ['a'], personIds: ['b'] })).toEqual(['a'])
    expect(docEntityIds({ personIds: ['b'] })).toEqual(['b'])
    expect(hasAllEntities({ entityIds: ['a', 'b'] }, ['b', 'a'])).toBe(true)
    expect(hasAllEntities({ entityIds: ['a'] }, ['a', 'b'])).toBe(false)
  })

  it('builds picker options with type hints for non-people', () => {
    const list: Entity[] = [
      { id: 'p', name: 'Ada', type: 'person', color: '#6366f1', relationship: '' },
      { id: 'c', name: 'Miso', type: 'pet', color: 'red', relationship: '' },
    ]
    const opts = entityOptions(list, (type) => type.toUpperCase())
    expect(opts.map((o) => [o.id, o.hint])).toEqual([
      ['p', undefined],
      ['c', 'PET'],
    ])
    expect(opts[1]!.icon).toBe(PawPrint)
  })
})
