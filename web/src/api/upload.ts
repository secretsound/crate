import { apiUrl, ApiError, baseHeaders } from './client'
import { activeSpaceFilter } from './access'
import type { ApiErrorBody, ID, UploadedDocument } from './types'

export interface UploadOptions {
  folderId?: ID | null
  spaceId?: ID | null
  title?: string
  onProgress?: (fraction: number) => void
  signal?: AbortSignal
}

/**
 * Multipart upload via XHR so we can report upload progress (fetch can't).
 */
export function uploadDocuments(files: File[], opts: UploadOptions = {}): Promise<UploadedDocument[]> {
  const form = new FormData()
  for (const file of files) form.append('file', file, file.name)
  if (opts.folderId) form.append('folderId', opts.folderId)
  const space = opts.spaceId ?? activeSpaceFilter()
  if (space) form.append('spaceId', space)
  if (opts.title) form.append('title', opts.title)

  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', apiUrl('/documents'))
    xhr.withCredentials = true
    for (const [k, v] of Object.entries(baseHeaders)) xhr.setRequestHeader(k, v)

    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) opts.onProgress?.(e.loaded / e.total)
    }
    xhr.onload = () => {
      let data: unknown = null
      try {
        data = xhr.responseText ? JSON.parse(xhr.responseText) : null
      } catch {
        // ignore
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        opts.onProgress?.(1)
        resolve(((data as { items?: UploadedDocument[] })?.items ?? []) as UploadedDocument[])
      } else {
        const err = (data as Partial<ApiErrorBody>)?.error
        reject(new ApiError(xhr.status, err?.code ?? `http_${xhr.status}`, err?.message ?? xhr.statusText))
      }
    }
    xhr.onerror = () => reject(new ApiError(0, 'network_error', 'Network error'))
    xhr.onabort = () => reject(new DOMException('Aborted', 'AbortError'))
    opts.signal?.addEventListener('abort', () => xhr.abort())
    xhr.send(form)
  })
}
