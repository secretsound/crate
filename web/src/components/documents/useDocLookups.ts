import type { Document } from '@/api'
import { useLookups } from '@/queries'
import { safeColor } from '@/lib/palette'
import { folderLabel } from '@/lib/folder-tree'
import type { CardLookups } from './types'

/** Resolves ids on a document into display names. */
export function useDocLookups() {
  const lookups = useLookups()

  function card(doc: Document): CardLookups {
    const l = lookups.value
    return {
      correspondentName: doc.correspondentId ? l.correspondents.byId.get(doc.correspondentId)?.name : undefined,
      tags: doc.tagIds
        .map((id) => l.tags.byId.get(id))
        .filter((x) => !!x)
        .map((x) => ({ id: x.id, name: x.name, color: safeColor(x.color) })),
    }
  }

  function correspondent(doc: Document) {
    return doc.correspondentId ? lookups.value.correspondents.byId.get(doc.correspondentId)?.name : undefined
  }

  function documentType(doc: Document) {
    return doc.documentTypeId ? lookups.value.documentTypes.byId.get(doc.documentTypeId)?.name : undefined
  }

  function folder(doc: Document) {
    return doc.folderId ? folderLabel(lookups.value.folders.list, doc.folderId) : undefined
  }

  return { lookups, card, correspondent, documentType, folder }
}
