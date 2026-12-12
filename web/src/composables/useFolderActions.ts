import * as api from '@/api'
import type { Folder, ID, Items } from '@/api'
import { i18n } from '@/i18n'
import { descendantIds } from '@/lib/folder-tree'
import { deferredDelete, notifyError, notifyUndo } from '@/lib/notify'
import { queryClient as qc } from '@/queries/client'
import { qk } from '@/queries/keys'
import { invalidateDocumentData } from '@/queries/cache'

const t = i18n.global.t

function getFolders(): Folder[] {
  return qc.getQueryData<Items<Folder>>(qk.folders)?.items ?? []
}

function setFolders(fn: (items: Folder[]) => Folder[]) {
  qc.setQueryData<Items<Folder>>(qk.folders, (old) => (old ? { items: fn(old.items) } : old))
}

export async function createFolder(name: string, parentId: ID | null): Promise<Folder | null> {
  try {
    const folder = await api.folders.create({ name: name.trim(), parentId })
    setFolders((items) => [...items, folder])
    void qc.invalidateQueries({ queryKey: qk.folders })
    void qc.invalidateQueries({ queryKey: qk.stats })
    return folder
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
    return null
  }
}

export async function renameFolder(id: ID, name: string) {
  const before = getFolders()
  setFolders((items) => items.map((f) => (f.id === id ? { ...f, name: name.trim() } : f)))
  try {
    await api.folders.update(id, { name: name.trim() })
  } catch (err) {
    setFolders(() => before)
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    void qc.invalidateQueries({ queryKey: qk.folders })
  }
}

export async function moveFolder(id: ID, parentId: ID | null, opts: { undo?: boolean } = {}) {
  const folders = getFolders()
  const folder = folders.find((f) => f.id === id)
  if (!folder || folder.parentId === parentId || id === parentId) return
  if (parentId && descendantIds(folders, id).has(parentId)) return
  const previousParent = folder.parentId
  setFolders((items) => items.map((f) => (f.id === id ? { ...f, parentId } : f)))
  try {
    await api.folders.update(id, { parentId })
  } catch (err) {
    setFolders(() => folders)
    notifyError(t('toasts.updateFailed'), err)
    return
  } finally {
    void qc.invalidateQueries({ queryKey: qk.folders })
  }
  if (opts.undo === false) return
  const target = parentId ? (folders.find((f) => f.id === parentId)?.name ?? '') : t('browse.root')
  notifyUndo(t('toasts.folderMoved', { name: target }), () => void moveFolder(id, previousParent, { undo: false }))
}

export function deleteFolder(id: ID, onHidden?: () => void) {
  const folders = getFolders()
  const folder = folders.find((f) => f.id === id)
  if (!folder) return
  const hidden = descendantIds(folders, id)
  hidden.add(id)
  deferredDelete({
    message: t('toasts.folderDeleted', { name: folder.name }),
    ids: [...hidden],
    hide: () => {
      setFolders((items) => items.filter((f) => !hidden.has(f.id)))
      onHidden?.()
    },
    restore: () => setFolders(() => folders),
    commit: async () => {
      await api.folders.remove(id)
      await invalidateDocumentData(qc)
    },
  })
}
