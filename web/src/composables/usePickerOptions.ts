import { computed } from 'vue'
import type { PickerOption } from '@/components/documents/types'
import { buildFolderTree, flattenTree } from '@/lib/folder-tree'
import { safeColor } from '@/lib/palette'
import { useCorrespondents, useDocumentTypes, useFolders, useTags } from '@/queries'

export function useFolderOptions() {
  const folders = useFolders()
  return computed<PickerOption[]>(() =>
    flattenTree(buildFolderTree(folders.data.value ?? [])).map((f) => ({ id: f.id, label: f.name, depth: f.depth })),
  )
}

export function useTagOptions() {
  const tags = useTags()
  return computed<PickerOption[]>(() =>
    (tags.data.value ?? []).map((t) => ({ id: t.id, label: t.name, color: safeColor(t.color) })),
  )
}

export function useCorrespondentOptions() {
  const list = useCorrespondents()
  return computed<PickerOption[]>(() => (list.data.value ?? []).map((c) => ({ id: c.id, label: c.name })))
}

export function useDocumentTypeOptions() {
  const list = useDocumentTypes()
  return computed<PickerOption[]>(() => (list.data.value ?? []).map((c) => ({ id: c.id, label: c.name })))
}
