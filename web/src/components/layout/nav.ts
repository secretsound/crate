import {
  BellRing,
  Boxes,
  Cable,
  Copy,
  DatabaseBackup,
  FileText,
  KeyRound,
  ListTodo,
  Server,
  Shapes,
  SlidersHorizontal,
  Sparkles,
  Tag,
  Trash2,
  UserCog,
  Users,
  Workflow,
} from '@lucide/vue'
import { computed, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, type LocationQuery } from 'vue-router'
import { useMe } from '@/queries'

function normalizeQuery(entries: [string, string][]) {
  return entries
    .filter(([, v]) => v !== '')
    .map(([k, v]) => `${k}=${v}`)
    .sort()
    .join('&')
}

/** Whether the current /documents URL shows exactly a saved view's query. */
export function savedViewMatches(viewQuery: string, path: string, query: LocationQuery) {
  if (path !== '/documents') return false
  const current: [string, string][] = []
  for (const [k, v] of Object.entries(query)) {
    for (const item of Array.isArray(v) ? v : [v]) if (typeof item === 'string') current.push([k, item])
  }
  return normalizeQuery([...new URLSearchParams(viewQuery.replace(/^\?/, '')).entries()]) === normalizeQuery(current)
}

export interface NavLink {
  id: string
  to: string
  icon: Component
  label: string
  /** Overrides prefix matching, e.g. when one section's path nests another's. */
  active?: boolean
}

export interface NavSection {
  id: 'library' | 'organize' | 'automate' | 'admin'
  label: string
  items: NavLink[]
}

type Translate = (key: string) => string

/**
 * Pure builder for the grouped navigation so the order can be tested.
 * Library lists All documents first; the sidebar and phone menu render the
 * folder tree and smart folders directly after it, before the rest.
 */
export function buildNavSections(t: Translate, opts: { isAdmin: boolean; path?: string; routeName?: string }): NavSection[] {
  const path = opts.path ?? ''
  const library: NavLink[] = [
    { id: 'documents', to: '/documents', icon: FileText, label: t('nav.allDocuments'), active: opts.routeName === 'documents' },
    { id: 'duplicates', to: '/duplicates', icon: Copy, label: t('nav.duplicates') },
    { id: 'trash', to: '/trash', icon: Trash2, label: t('nav.trash') },
  ]
  const organize: NavLink[] = [
    { id: 'tags', to: '/tags', icon: Tag, label: t('nav.tags') },
    { id: 'entities', to: '/entities', icon: Boxes, label: t('nav.entities') },
    { id: 'correspondents', to: '/correspondents', icon: Users, label: t('nav.correspondents') },
    { id: 'kinds', to: '/kinds', icon: Shapes, label: t('nav.documentTypes') },
    { id: 'fields', to: '/fields', icon: SlidersHorizontal, label: t('nav.fields') },
  ]
  const automate: NavLink[] = [
    { id: 'sources', to: '/sources', icon: Cable, label: t('nav.sources') },
    {
      id: 'automations',
      to: '/automations',
      icon: Workflow,
      label: t('nav.automations'),
      active: path.startsWith('/automations') && opts.routeName !== 'destinations',
    },
    { id: 'notifications', to: '/automations/destinations', icon: BellRing, label: t('nav.notifications') },
    { id: 'api-tokens', to: '/api-tokens', icon: KeyRound, label: t('nav.apiTokens') },
  ]
  const admin: NavLink[] = [
    { id: 'users', to: '/admin/users', icon: UserCog, label: t('nav.users') },
    { id: 'ai', to: '/admin/ai', icon: Sparkles, label: t('nav.ai') },
    { id: 'jobs', to: '/admin/jobs', icon: ListTodo, label: t('nav.jobs') },
    { id: 'system', to: '/admin/system', icon: Server, label: t('nav.system') },
    { id: 'data', to: '/admin/data', icon: DatabaseBackup, label: t('nav.importExport') },
  ]
  const out: NavSection[] = [
    { id: 'library', label: t('nav.library'), items: library },
    { id: 'organize', label: t('nav.organize'), items: organize },
    { id: 'automate', label: t('nav.automate'), items: automate },
  ]
  if (opts.isAdmin) out.push({ id: 'admin', label: t('nav.admin'), items: admin })
  return out
}

/** Grouped secondary navigation shared by the sidebar and the mobile account menu. */
export function useNavSections() {
  const { t } = useI18n()
  const route = useRoute()
  const me = useMe()
  const isAdmin = computed(() => me.data.value?.role === 'admin')

  const sections = computed<NavSection[]>(() =>
    buildNavSections((k) => t(k), { isAdmin: isAdmin.value, path: route.path, routeName: String(route.name ?? '') }),
  )
  const byId = (id: NavSection['id']) => computed(() => sections.value.find((s) => s.id === id)?.items ?? [])

  return { sections, library: byId('library'), organize: byId('organize'), automate: byId('automate'), admin: byId('admin'), isAdmin }
}
