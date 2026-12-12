<script setup lang="ts">
import { RotateCcw, Trash2, X } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Tip from '@/components/ui/Tip.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import DocumentThumb from '@/components/documents/DocumentThumb.vue'
import { useDocLookups } from '@/components/documents/useDocLookups'
import { useTrash } from '@/queries'
import { purgeDocuments, restoreDocuments } from '@/composables/useDocumentActions'
import { formatBytes, formatDate } from '@/lib/format'

const { t, locale } = useI18n()
const trash = useTrash()
const look = useDocLookups()

function restoreAll() {
  const ids = trash.data.value?.map((d) => d.id) ?? []
  if (ids.length) void restoreDocuments(ids)
}

function emptyAll() {
  purgeDocuments(trash.data.value?.map((d) => d.id) ?? [], true)
}
</script>

<template>
  <div class="mx-auto w-full max-w-4xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('trash.title')" :subtitle="t('trash.subtitle')">
      <template v-if="trash.data.value?.length">
        <Button variant="destructive-ghost" @click="emptyAll"><Trash2 /> {{ t('trash.emptyTrash') }}</Button>
        <Button variant="outline" @click="restoreAll"><RotateCcw /> {{ t('trash.restoreAll') }}</Button>
      </template>
    </PageHeader>

    <div v-if="trash.isPending.value" class="overflow-hidden rounded-xl border border-border">
      <div v-for="i in 4" :key="i" class="flex h-16 items-center gap-3 border-b border-border px-4 last:border-0">
        <Skeleton class="h-10 w-8" /><Skeleton class="h-4 w-56" />
      </div>
    </div>

    <EmptyState
      v-else-if="!trash.data.value?.length"
      :icon="Trash2"
      :title="t('trash.emptyTitle')"
      :description="t('trash.emptyBody')"
      class="rounded-xl border border-dashed border-border-strong"
    >
      <Button variant="outline" @click="$router.push('/documents')">{{ t('nav.allDocuments') }}</Button>
    </EmptyState>

    <TransitionGroup v-else tag="ul" class="overflow-hidden rounded-xl border border-border bg-card" leave-active-class="transition-opacity duration-150" leave-to-class="opacity-0">
      <li v-for="doc in trash.data.value" :key="doc.id" class="flex min-h-16 items-center gap-3 border-b border-border px-4 py-2 last:border-0">
        <DocumentThumb :doc="doc" class="h-11 w-8 shrink-0 rounded-sm border border-border opacity-70" />
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium">{{ doc.title }}</div>
          <div class="truncate text-xs text-muted-foreground">
            <template v-if="look.correspondent(doc)">{{ look.correspondent(doc) }} · </template>
            {{ formatDate(doc.documentDate ?? doc.createdAt, locale) }} · {{ formatBytes(doc.size, locale) }}
          </div>
        </div>
        <Button variant="outline" size="sm" @click="restoreDocuments([doc.id])"><RotateCcw /> {{ t('actions.restore') }}</Button>
        <Tip :content="t('trash.deleteForever')">
          <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('trash.deleteForever')" @click="purgeDocuments([doc.id])"><X /></Button>
        </Tip>
      </li>
    </TransitionGroup>
  </div>
</template>
