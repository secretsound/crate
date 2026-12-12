import { describe, expect, it } from 'vitest'
import { buildNavSections, savedViewMatches } from './nav'

describe('savedViewMatches', () => {
  it('matches the same query regardless of order', () => {
    expect(savedViewMatches('tag=a&from=b', '/documents', { from: 'b', tag: 'a' })).toBe(true)
    expect(savedViewMatches('?field=x&field=y', '/documents', { field: ['y', 'x'] })).toBe(true)
  })

  it('rejects other paths, extra or missing params', () => {
    expect(savedViewMatches('tag=a', '/folders', { tag: 'a' })).toBe(false)
    expect(savedViewMatches('tag=a', '/documents', {})).toBe(false)
    expect(savedViewMatches('tag=a', '/documents', { tag: 'a', status: 'ready' })).toBe(false)
  })
})

const t = (key: string) => key
const ids = (section: { items: { id: string }[] }) => section.items.map((i) => i.id)

describe('buildNavSections', () => {
  it('orders sections and items for administrators', () => {
    const sections = buildNavSections(t, { isAdmin: true })
    expect(sections.map((s) => s.id)).toEqual(['library', 'organize', 'automate', 'admin'])
    const by = Object.fromEntries(sections.map((s) => [s.id, ids(s)]))
    expect(by.library).toEqual(['documents', 'duplicates', 'shares', 'trash'])
    expect(by.organize).toEqual(['tags', 'entities', 'correspondents', 'kinds', 'fields', 'gaps', 'checklists', 'retention'])
    expect(by.automate).toEqual(['sources', 'labels', 'cover-sheets', 'automations', 'notifications', 'api-tokens'])
    expect(by.admin).toEqual(['users', 'sso', 'spaces', 'guests', 'audit', 'ai', 'jobs', 'system', 'logs', 'data'])
  })

  it('routes the new pages', () => {
    const items = buildNavSections(t, { isAdmin: true }).flatMap((s) => s.items)
    expect(items.find((i) => i.id === 'ai')?.to).toBe('/admin/ai')
    expect(items.find((i) => i.id === 'api-tokens')?.to).toBe('/api-tokens')
  })

  it('hides the admin section from other users', () => {
    const sections = buildNavSections(t, { isAdmin: false })
    expect(sections.map((s) => s.id)).toEqual(['library', 'organize', 'automate'])
  })

  it('keeps notifications from lighting up automations', () => {
    const sections = buildNavSections(t, { isAdmin: false, path: '/automations/destinations', routeName: 'destinations' })
    expect(sections[2]!.items.find((i) => i.id === 'automations')?.active).toBe(false)
  })
})
