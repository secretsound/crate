import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { ID } from '@/api'

export type BulkDialogKind = 'move' | 'addTags' | 'removeTags' | 'correspondent' | 'documentType'

export const useBulk = defineStore('bulk', () => {
  const request = ref<{ kind: BulkDialogKind; ids: ID[]; onDone?: () => void } | null>(null)

  function open(kind: BulkDialogKind, ids: ID[], onDone?: () => void) {
    if (ids.length) request.value = { kind, ids, onDone }
  }

  return { request, open }
})
