<script setup lang="ts">
import { ref } from 'vue'
import type { Document } from '@/api'
import type { ViewMode } from '@/stores/preferences'
import DocumentCard from './DocumentCard.vue'
import Snippet from './Snippet.vue'
import StatusBadge from './StatusBadge.vue'
import TagPill from './TagPill.vue'
import ViewSwitcher from './ViewSwitcher.vue'
import { TAG_COLORS } from '@/lib/palette'

const base: Document = {
  id: 'story_1',
  title: 'Northwind checking statement November 2026',
  originalFilename: 'statement-2026-11.pdf',
  mimeType: 'application/pdf',
  size: 284_000,
  pageCount: 3,
  checksum: '',
  status: 'ready',
  error: null,
  folderId: null,
  correspondentId: 'c1',
  documentTypeId: null,
  tagIds: [],
  asn: null,
  documentDate: '2026-11-30',
  createdAt: '2026-12-01T09:00:00Z',
  updatedAt: '2026-12-01T09:00:00Z',
  hasArchive: true,
  notes: '',
}
const docs: Document[] = [
  base,
  { ...base, id: 'story_2', title: 'Scan 2026-12-11 09.14', status: 'processing', documentDate: null },
  { ...base, id: 'story_3', title: 'IMG 5530', mimeType: 'image/heic', status: 'failed', error: 'Unsupported image' },
]
const lookups = {
  correspondentName: 'Northwind Bank',
  tags: [
    { id: 't1', name: 'Finance', color: '#3b82f6' },
    { id: 't2', name: 'To pay', color: '#ef4444' },
  ],
}
const selected = ref(new Set<string>(['story_1']))
const view = ref<ViewMode>('folders')
</script>

<template>
  <Story title="Documents" group="documents">
    <Variant title="Cards">
      <div class="grid max-w-3xl grid-cols-3 gap-3">
        <DocumentCard
          v-for="d in docs"
          :key="d.id"
          :doc="d"
          :lookups="lookups"
          :selected="selected.has(d.id)"
          selection-mode
          @toggle="selected.has(d.id) ? selected.delete(d.id) : selected.add(d.id)"
        />
      </div>
    </Variant>
    <Variant title="Tags and status">
      <div class="flex flex-col gap-4">
        <div class="flex flex-wrap gap-1.5">
          <TagPill v-for="c in TAG_COLORS" :key="c.id" :name="c.id" :color="c.hex" size="md" />
        </div>
        <div class="flex flex-wrap gap-1.5"><TagPill name="Removable" color="#8b5cf6" removable size="md" /></div>
        <div class="flex flex-wrap gap-2">
          <StatusBadge status="pending" />
          <StatusBadge status="processing" />
          <StatusBadge status="ready" />
          <StatusBadge status="failed" />
        </div>
      </div>
    </Variant>
    <Variant title="Search snippet">
      <p class="max-w-lg text-sm text-muted-foreground">
        <Snippet snippet="…your <mark>insurance</mark> premium will change on January 7. &lt;b&gt;Not bold&lt;/b&gt; &amp; safe." />
      </p>
    </Variant>
    <Variant title="View switcher">
      <ViewSwitcher v-model="view" />
    </Variant>
  </Story>
</template>
