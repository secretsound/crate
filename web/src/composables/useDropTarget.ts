import { ref } from 'vue'
import type { ID } from '@/api'
import { dragKind, readDrop } from '@/lib/dnd'
import { moveDocuments } from './useDocumentActions'
import { moveFolder } from './useFolderActions'
import { useUploads } from '@/stores/uploads'

/**
 * Makes an element a drop target for documents/folders (move) and files (upload).
 * `folderId: null` means "Unfiled" / root. Keys are bare event names for `v-on="handlers"`.
 */
export function useFolderDropTarget(getFolderId: () => ID | null, opts: { acceptFiles?: boolean } = {}) {
  const over = ref(false)
  let depth = 0
  const uploads = useUploads()

  function accepts(e: DragEvent) {
    const kind = dragKind(e)
    return kind === 'documents' || kind === 'folder' || (kind === 'files' && opts.acceptFiles !== false)
  }

  const handlers = {
    dragenter(e: DragEvent) {
      if (!accepts(e)) return
      e.preventDefault()
      depth++
      over.value = true
    },
    dragover(e: DragEvent) {
      if (!accepts(e)) return
      e.preventDefault()
      e.stopPropagation()
      if (e.dataTransfer) e.dataTransfer.dropEffect = dragKind(e) === 'files' ? 'copy' : 'move'
    },
    dragleave() {
      depth = Math.max(0, depth - 1)
      if (depth === 0) over.value = false
    },
    drop(e: DragEvent) {
      if (!accepts(e)) return
      e.preventDefault()
      e.stopPropagation()
      depth = 0
      over.value = false
      const target = getFolderId()
      const data = readDrop(e)
      if (data.documents?.length) void moveDocuments(data.documents, target)
      else if (data.folder && data.folder !== target) void moveFolder(data.folder, target)
      else if (data.files?.length) void uploads.upload(data.files, target)
    },
  }

  return { over, handlers }
}
