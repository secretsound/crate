import * as api from '@/api'
import type { ID, Items } from '@/api'
import { i18n } from '@/i18n'
import { deferredDelete, notifyError } from '@/lib/notify'
import { DEFAULT_TAG_COLOR, TAG_COLORS } from '@/lib/palette'
import { queryClient as qc } from '@/queries/client'
import { qk } from '@/queries/keys'
import { invalidateDocumentData } from '@/queries/cache'

const t = i18n.global.t

export type TaxonomyKind = 'tags' | 'correspondents' | 'documentTypes'

const resources = {
  tags: { key: qk.tags, api: api.tags },
  correspondents: { key: qk.correspondents, api: api.correspondents },
  documentTypes: { key: qk.documentTypes, api: api.documentTypes },
} as const

type Named = { id: ID; name: string }

function setItems(kind: TaxonomyKind, fn: (items: Named[]) => Named[]) {
  qc.setQueryData<Items<Named>>(resources[kind].key, (old) => (old ? { items: fn(old.items) } : old))
}

/** Picks a palette color not yet used by many tags, so new tags look distinct. */
function nextTagColor(): string {
  const used = (qc.getQueryData<Items<{ color: string }>>(qk.tags)?.items ?? []).map((x) => x.color.toLowerCase())
  const counts = TAG_COLORS.map((c) => used.filter((u) => u === c.hex).length)
  const min = Math.min(...counts)
  return TAG_COLORS[counts.indexOf(min)]?.hex ?? DEFAULT_TAG_COLOR
}

export async function createTaxonomy(kind: TaxonomyKind, name: string, color?: string): Promise<Named | null> {
  try {
    const item =
      kind === 'tags'
        ? await api.tags.create({ name: name.trim(), color: color ?? nextTagColor() })
        : await resources[kind].api.create({ name: name.trim() })
    setItems(kind, (items) => [...items, item])
    void qc.invalidateQueries({ queryKey: resources[kind].key })
    return item
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
    return null
  }
}

export async function updateTaxonomy(kind: TaxonomyKind, id: ID, patch: { name?: string; color?: string }) {
  const before = qc.getQueryData(resources[kind].key)
  setItems(kind, (items) => items.map((i) => (i.id === id ? { ...i, ...patch } : i)))
  try {
    if (kind === 'tags') await api.tags.update(id, patch)
    else await resources[kind].api.update(id, { name: patch.name ?? '' })
  } catch (err) {
    qc.setQueryData(resources[kind].key, before)
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    void qc.invalidateQueries({ queryKey: resources[kind].key })
  }
}

export function deleteTaxonomy(kind: TaxonomyKind, item: Named) {
  const before = qc.getQueryData(resources[kind].key)
  deferredDelete({
    message: kind === 'tags' ? t('toasts.tagDeleted', { name: item.name }) : t('toasts.itemDeleted', { name: item.name }),
    ids: [item.id],
    hide: () => setItems(kind, (items) => items.filter((i) => i.id !== item.id)),
    restore: () => qc.setQueryData(resources[kind].key, before),
    commit: async () => {
      await resources[kind].api.remove(item.id)
      await invalidateDocumentData(qc)
    },
  })
}
