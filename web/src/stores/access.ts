import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { ID, Sensitivity } from '@/api'

export type ShareTarget =
  | { kind: 'document'; documentId: ID; title?: string; sensitivity?: Sensitivity }
  | { kind: 'folder'; folderId: ID; title?: string }
  | { kind: 'selection'; documentIds: ID[]; title?: string }

/** Requests for the share-link and sensitivity/space dialogs mounted in the app shell. */
export const useAccessUi = defineStore('access-ui', () => {
  const shareRequest = ref<ShareTarget | null>(null)
  const classifyRequest = ref<{ ids: ID[]; onDone?: () => void } | null>(null)

  function openShare(target: ShareTarget) {
    shareRequest.value = target
  }
  function openClassify(ids: ID[], onDone?: () => void) {
    if (ids.length) classifyRequest.value = { ids, onDone }
  }
  return { shareRequest, classifyRequest, openShare, openClassify }
})
