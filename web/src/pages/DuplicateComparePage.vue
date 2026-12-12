<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import PdfViewer from '@/components/documents/PdfViewer.vue'
import { notify, notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { qk } from '@/queries/keys'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const id = computed(() => String(route.params.id))
const pairs = useQuery({ queryKey: qk.duplicates, queryFn: api.duplicates.list })
const pair = computed(() => pairs.data.value?.items.find((p) => p.document.id === id.value))

async function ignore() {
  const item = pair.value
  if (!item) return
  try {
    await api.documents.ignoreDuplicate(item.document.id, item.of?.id)
    notify(t('duplicates.ignored'))
    await queryClient.invalidateQueries({ queryKey: qk.duplicates })
    await router.push('/duplicates')
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <header class="flex h-14 shrink-0 items-center justify-between gap-3 border-b border-border px-4">
      <div class="min-w-0">
        <h1 class="truncate text-[15px] font-semibold">{{ t('duplicates.compare') }}</h1>
        <p v-if="pair" class="truncate text-xs text-muted-foreground">{{ pair.document.title }} · {{ pair.of?.title }}</p>
      </div>
      <div class="flex gap-2">
        <Button variant="outline" size="sm" @click="router.push('/duplicates')">{{ t('common.back') }}</Button>
        <Button size="sm" :disabled="!pair" @click="ignore">{{ t('duplicates.ignore') }}</Button>
      </div>
    </header>
    <div v-if="pair" class="grid min-h-0 flex-1 md:grid-cols-2">
      <section class="flex min-h-0 flex-col border-b border-border md:border-r md:border-b-0">
        <RouterLink :to="`/documents/${pair.document.id}`" class="border-b border-border px-3 py-2 text-sm font-medium hover:underline">
          {{ pair.document.title }}
        </RouterLink>
        <PdfViewer :src="api.documents.previewUrl(pair.document.id)" />
      </section>
      <section v-if="pair.of" class="flex min-h-0 flex-col">
        <RouterLink :to="`/documents/${pair.of.id}`" class="border-b border-border px-3 py-2 text-sm font-medium hover:underline">
          {{ pair.of.title }}
        </RouterLink>
        <PdfViewer :src="api.documents.previewUrl(pair.of.id)" />
      </section>
    </div>
  </div>
</template>
