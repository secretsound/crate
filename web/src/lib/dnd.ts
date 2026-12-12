import type { ID } from '@/api'

export const DOCS_MIME = 'application/x-crate-documents'
export const FOLDER_MIME = 'application/x-crate-folder'

export function startDocumentDrag(e: DragEvent, ids: ID[], label: string) {
  if (!e.dataTransfer) return
  e.dataTransfer.effectAllowed = 'move'
  e.dataTransfer.setData(DOCS_MIME, JSON.stringify(ids))
  e.dataTransfer.setData('text/plain', label)
  setDragImage(e, label, ids.length)
}

export function startFolderDrag(e: DragEvent, id: ID, label: string) {
  if (!e.dataTransfer) return
  e.dataTransfer.effectAllowed = 'move'
  e.dataTransfer.setData(FOLDER_MIME, id)
  e.dataTransfer.setData('text/plain', label)
  setDragImage(e, label, 1)
}

/** During dragover only types are readable. */
export function dragKind(e: DragEvent): 'documents' | 'folder' | 'files' | null {
  const types = e.dataTransfer?.types ?? []
  if (types.includes(DOCS_MIME)) return 'documents'
  if (types.includes(FOLDER_MIME)) return 'folder'
  if (types.includes('Files')) return 'files'
  return null
}

export function readDrop(e: DragEvent): { documents?: ID[]; folder?: ID; files?: File[] } {
  const dt = e.dataTransfer
  if (!dt) return {}
  const docs = dt.getData(DOCS_MIME)
  if (docs) {
    try {
      return { documents: JSON.parse(docs) as ID[] }
    } catch {
      return {}
    }
  }
  const folder = dt.getData(FOLDER_MIME)
  if (folder) return { folder }
  if (dt.files?.length) return { files: [...dt.files] }
  return {}
}

/** A small pill as the drag ghost, instead of a screenshot of the row. */
function setDragImage(e: DragEvent, label: string, count: number) {
  if (!e.dataTransfer || typeof document === 'undefined') return
  const el = document.createElement('div')
  el.textContent = count > 1 ? `${count} × ${label}` : label
  Object.assign(el.style, {
    position: 'fixed',
    top: '-1000px',
    left: '-1000px',
    padding: '6px 10px',
    borderRadius: '8px',
    font: '500 13px Inter Variable, system-ui, sans-serif',
    background: 'var(--primary)',
    color: 'var(--primary-foreground)',
    boxShadow: 'var(--shadow-md)',
    maxWidth: '260px',
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
  })
  document.body.appendChild(el)
  e.dataTransfer.setDragImage(el, 12, 12)
  requestAnimationFrame(() => el.remove())
}
