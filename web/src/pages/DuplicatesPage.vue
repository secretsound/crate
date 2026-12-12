<script setup lang="ts">
import { useQuery } from '@tanstack/vue-query'
import { Copy } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import EmptyState from '@/components/ui/EmptyState.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import DocumentThumb from '@/components/documents/DocumentThumb.vue'
import { qk } from '@/queries/keys'

const { t } = useI18n()
const pairs = useQuery({ queryKey: qk.duplicates, queryFn: api.duplicates.list })
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8">
    <PageHeader :title="t('duplicates.title')" :subtitle="t('duplicates.subtitle')" />
    <EmptyState
      v-if="pairs.isSuccess.value && !pairs.data.value?.items.length"
      :icon="Copy"
      :title="t('duplicates.empty')"
      :description="t('duplicates.emptyBody')"
    />
    <ul v-else class="flex flex-col gap-2">
      <li v-for="pair in pairs.data.value?.items" :key="pair.document.id">
        <RouterLink
          :to="`/duplicates/${pair.document.id}`"
          class="flex items-center gap-3 rounded-xl border border-border bg-card p-3 hover:border-border-strong"
        >
          <DocumentThumb :doc="pair.document" class="h-12 w-9 rounded border border-border" />
          <div class="min-w-0 flex-1">
            <div class="truncate text-sm font-medium">{{ pair.document.title }}</div>
            <div class="truncate text-xs text-muted-foreground">{{ t('duplicates.of') }} {{ pair.of?.title ?? t('common.unknown') }}</div>
          </div>
          <span class="text-xs text-muted-foreground">{{ t('duplicates.compare') }}</span>
        </RouterLink>
      </li>
    </ul>
  </div>
</template>
