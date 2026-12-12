<script setup lang="ts">
import { FileText, Search } from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import { refDebounced } from '@vueuse/core'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { search } from '@/api'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Spinner from '@/components/ui/Spinner.vue'

const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ pick: [doc: { id: string; title: string }] }>()
const { t } = useI18n()
const q = ref('')
const debounced = refDebounced(q, 250)

const results = useQuery({
  queryKey: ['smart', 'checklist-attach', debounced] as const,
  queryFn: ({ signal }) => search.query({ q: debounced.value.trim(), limit: 8 }, signal),
  enabled: () => open.value && debounced.value.trim().length > 1,
})

function pick(doc: { id: string; title: string }) {
  emit('pick', doc)
  open.value = false
  q.value = ''
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('smart.checklists.attachTitle')" :description="t('smart.checklists.attachBody')">
    <div class="relative">
      <Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input v-model="q" class="pl-9" :placeholder="t('smart.checklists.attachSearch')" :aria-label="t('smart.checklists.attachSearch')" />
    </div>
    <div class="mt-3 min-h-24">
      <div v-if="results.isFetching.value" class="flex justify-center py-6"><Spinner /></div>
      <p v-else-if="debounced.trim().length < 2" class="py-6 text-center text-sm text-muted-foreground">{{ t('smart.checklists.attachHint') }}</p>
      <p v-else-if="!results.data.value?.items.length" class="py-6 text-center text-sm text-muted-foreground">{{ t('smart.checklists.attachNone') }}</p>
      <ul v-else class="flex flex-col gap-1">
        <li v-for="hit in results.data.value.items" :key="hit.document.id">
          <button
            type="button"
            class="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left text-sm hover:bg-hover"
            @click="pick(hit.document)"
          >
            <FileText class="size-4 shrink-0 text-muted-foreground" />
            <span class="truncate">{{ hit.document.title }}</span>
          </button>
        </li>
      </ul>
    </div>
  </Dialog>
</template>
