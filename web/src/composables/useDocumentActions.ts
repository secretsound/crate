import * as api from '@/api'
import type { Document, DocumentPatch, Folder, ID } from '@/api'
import { i18n } from '@/i18n'
import { docEntityIds } from '@/lib/entities'
import { deferredDelete, notifyError, notifyUndo, notify } from '@/lib/notify'
import { queryClient as qc } from '@/queries/client'
import { qk } from '@/queries/keys'
import {
  findCachedDocument,
  invalidateDocumentData,
  patchDocuments,
  removeDocuments,
  restoreSnapshot,
  snapshotDocuments,
} from '@/queries/cache'

const t = i18n.global.t

async function optimistic<T>(apply: () => void, run: () => Promise<T>, errorTitle = t('toasts.updateFailed')) {
  await qc.cancelQueries({ queryKey: qk.documents })
  const snapshot = snapshotDocuments(qc)
  apply()
  try {
    return await run()
  } catch (err) {
    restoreSnapshot(qc, snapshot)
    notifyError(errorTitle, err)
    throw err
  } finally {
    void invalidateDocumentData(qc)
  }
}

function folderName(id: ID | null) {
  if (!id) return t('browse.unfiled')
  return qc.getQueryData<{ items: Folder[] }>(qk.folders)?.items.find((f) => f.id === id)?.name ?? ''
}

export function updateDocument(id: ID, patch: DocumentPatch) {
  return optimistic(
    () =>
      patchDocuments(qc, [id], (d) => ({
        ...d,
        ...(patch as Partial<Document>),
        notes: patch.notes === undefined ? d.notes : (patch.notes ?? ''),
      })),
    async () => {
      const doc = await api.documents.update(id, patch)
      qc.setQueryData(qk.document(id), doc)
      return doc
    },
  )
}

export async function moveDocuments(ids: ID[], folderId: ID | null, opts: { undo?: boolean } = {}) {
  const previous = new Map<ID, ID | null>()
  for (const id of ids) previous.set(id, findCachedDocument(qc, id)?.folderId ?? null)
  const moving = ids.filter((id) => previous.get(id) !== folderId)
  if (!moving.length) return
  await optimistic(
    () => patchDocuments(qc, moving, (d) => ({ ...d, folderId })),
    () => api.documents.bulk({ ids: moving, action: 'move', folderId }),
  )
  if (opts.undo === false) return
  const count = moving.length
  const message = folderId
    ? t('toasts.moved', { count, name: folderName(folderId) }, count)
    : t('toasts.movedToUnfiled', { count }, count)
  notifyUndo(message, () => {
    const groups = new Map<ID | null, ID[]>()
    for (const id of moving) {
      const prev = previous.get(id) ?? null
      groups.set(prev, [...(groups.get(prev) ?? []), id])
    }
    for (const [prev, group] of groups) void moveDocuments(group, prev, { undo: false })
  })
}

export async function trashDocuments(ids: ID[]) {
  if (!ids.length) return
  await optimistic(
    () => removeDocuments(qc, ids),
    async () => {
      if (ids.length === 1) await api.documents.remove(ids[0]!)
      else await api.documents.bulk({ ids, action: 'delete' })
    },
    t('toasts.deleteFailed'),
  )
  notifyUndo(t('toasts.movedToTrash', { count: ids.length }, ids.length), () => void restoreDocuments(ids, false))
}

export async function restoreDocuments(ids: ID[], announce = true) {
  qc.setQueryData<{ items: Document[] }>(qk.trash, (old) =>
    old ? { items: old.items.filter((d) => !ids.includes(d.id)) } : old,
  )
  try {
    await Promise.all(ids.map((id) => api.documents.restore(id)))
    if (announce) notify(t('toasts.restored', { count: ids.length }, ids.length))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    void invalidateDocumentData(qc)
  }
}

/** Permanently deletes trashed documents, after an undo window. */
export function purgeDocuments(ids: ID[], all = false) {
  if (!ids.length) return
  const previous = qc.getQueryData<{ items: Document[] }>(qk.trash)
  deferredDelete({
    message: t('toasts.purged', { count: ids.length }, ids.length),
    ids,
    hide: () =>
      qc.setQueryData<{ items: Document[] }>(qk.trash, (old) =>
        old ? { items: old.items.filter((d) => !ids.includes(d.id)) } : old,
      ),
    restore: () => qc.setQueryData(qk.trash, previous),
    commit: async () => {
      if (all) await api.documents.emptyTrash()
      else await Promise.all(ids.map((id) => api.documents.purge(id)))
      void qc.invalidateQueries({ queryKey: qk.stats })
    },
  })
}

export function addTags(ids: ID[], tagIds: ID[]) {
  return optimistic(
    () => patchDocuments(qc, ids, (d) => ({ ...d, tagIds: [...new Set([...d.tagIds, ...tagIds])] })),
    () => api.documents.bulk({ ids, action: 'addTags', tagIds }),
  )
}

export function removeTags(ids: ID[], tagIds: ID[]) {
  return optimistic(
    () => patchDocuments(qc, ids, (d) => ({ ...d, tagIds: d.tagIds.filter((x) => !tagIds.includes(x)) })),
    () => api.documents.bulk({ ids, action: 'removeTags', tagIds }),
  )
}

export function addEntities(ids: ID[], entityIds: ID[]) {
  return optimistic(
    () => patchDocuments(qc, ids, (d) => ({ ...d, entityIds: [...new Set([...docEntityIds(d), ...entityIds])] })),
    () => api.documents.bulk({ ids, action: 'addEntities', entityIds }),
  )
}

export function removeEntities(ids: ID[], entityIds: ID[]) {
  return optimistic(
    () => patchDocuments(qc, ids, (d) => ({ ...d, entityIds: docEntityIds(d).filter((x) => !entityIds.includes(x)) })),
    () => api.documents.bulk({ ids, action: 'removeEntities', entityIds }),
  )
}

export function setCorrespondent(ids: ID[], correspondentId: ID | null) {
  return optimistic(
    () => patchDocuments(qc, ids, (d) => ({ ...d, correspondentId })),
    () => api.documents.bulk({ ids, action: 'setCorrespondent', correspondentId }),
  )
}

export function setDocumentType(ids: ID[], documentTypeId: ID | null) {
  return optimistic(
    () => patchDocuments(qc, ids, (d) => ({ ...d, documentTypeId })),
    () => api.documents.bulk({ ids, action: 'setDocumentType', documentTypeId }),
  )
}

export function setExcludeFromAi(ids: ID[], excludeFromAi: boolean) {
  return optimistic(
    () => patchDocuments(qc, ids, (d) => ({ ...d, excludeFromAi })),
    () => api.documents.bulk({ ids, action: 'setExcludeFromAi', excludeFromAi }),
  )
}
