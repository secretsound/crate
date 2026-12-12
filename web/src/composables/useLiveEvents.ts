import { onBeforeUnmount, onMounted } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import { connectEvents } from '@/api'
import { queryClient } from '@/queries/client'
import { qk } from '@/queries/keys'
import { invalidateDocumentData } from '@/queries/cache'
import { useUploads } from '@/stores/uploads'

/** Connects the SSE stream: feeds the processing tray and keeps queries fresh. */
export function useLiveEvents() {
  const uploads = useUploads()
  const changedDocs = new Set<string>()

  const flush = useDebounceFn(() => {
    for (const id of changedDocs) {
      void queryClient.invalidateQueries({ queryKey: qk.document(id) })
      void queryClient.invalidateQueries({ queryKey: qk.content(id) })
      void queryClient.invalidateQueries({ queryKey: qk.suggestions(id) })
    }
    changedDocs.clear()
    void invalidateDocumentData(queryClient)
  }, 400)

  let disconnect: (() => void) | null = null

  onMounted(() => {
    disconnect = connectEvents({
      job: (e) => {
        uploads.onJob(e)
        if (e.stage === 'done' || e.stage === 'failed') {
          changedDocs.add(e.documentId)
          void flush()
        } else if (e.stage === 'queued') {
          void queryClient.invalidateQueries({ queryKey: qk.stats })
        }
      },
      document: (e) => {
        changedDocs.add(e.id)
        void flush()
      },
      notification: () => {
        void queryClient.invalidateQueries({ queryKey: qk.notifications })
      },
    })
  })

  onBeforeUnmount(() => disconnect?.())
}
