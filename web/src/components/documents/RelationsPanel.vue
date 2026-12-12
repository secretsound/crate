<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { ID, RelationType, SearchHit } from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import { notifyError } from '@/lib/notify'
import { queryClient, useRelations } from '@/queries'
import { qk } from '@/queries/keys'

const props = defineProps<{ docId: ID }>()
const { t } = useI18n()
const relations = useRelations(() => props.docId)
const type = ref<RelationType>('related')
const query = ref('')
const hits = ref<SearchHit[]>([])
const types: RelationType[] = ['related', 'pays', 'supersedes', 'attachment-of']

const labels: Record<RelationType, string> = {
  related: 'relations.types.related',
  pays: 'relations.types.pays',
  supersedes: 'relations.types.supersedes',
  'attachment-of': 'relations.types.attachment',
}

async function refresh() {
  await queryClient.invalidateQueries({ queryKey: qk.relations(props.docId) })
  await queryClient.invalidateQueries({ queryKey: qk.document(props.docId) })
  await queryClient.invalidateQueries({ queryKey: qk.documents })
}

async function search() {
  const q = query.value.trim()
  if (!q) {
    hits.value = []
    return
  }
  const res = await api.search.query({ q, limit: 6 })
  hits.value = res.items.filter((h) => h.document.id !== props.docId)
}

async function add(id: ID) {
  try {
    await api.documents.addRelation(props.docId, { documentId: id, type: type.value })
    query.value = ''
    hits.value = []
    await refresh()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function remove(id: ID) {
  await api.documents.removeRelation(props.docId, id)
  await refresh()
}
</script>

<template>
  <section class="flex flex-col gap-2">
    <h2 class="text-xs font-medium text-muted-foreground">{{ t('relations.title') }}</h2>
    <p v-if="!relations.data.value?.length" class="text-[13px] text-subtle-foreground">{{ t('relations.empty') }}</p>
    <ul v-else class="flex flex-col gap-1">
      <li v-for="rel in relations.data.value" :key="rel.id" class="flex items-center gap-2 text-[13px]">
        <span class="shrink-0 text-muted-foreground">{{ t(labels[rel.type]) }}</span>
        <RouterLink :to="`/documents/${rel.document.id}`" class="min-w-0 flex-1 truncate hover:underline">{{ rel.document.title }}</RouterLink>
        <Button variant="ghost" size="sm" @click="remove(rel.id)">{{ t('common.delete') }}</Button>
      </li>
    </ul>
    <div class="flex gap-2">
      <select v-model="type" class="h-9 rounded-lg border border-input bg-background px-2 text-sm" :aria-label="t('relations.type')">
        <option v-for="item in types" :key="item" :value="item">{{ t(labels[item]) }}</option>
      </select>
      <Input v-model="query" :placeholder="t('relations.pick')" @keydown.enter.prevent="search" />
      <Button variant="outline" size="sm" @click="search">{{ t('common.search') }}</Button>
    </div>
    <ul v-if="hits.length" class="rounded-lg border border-border">
      <li v-for="hit in hits" :key="hit.document.id">
        <button type="button" class="flex w-full px-2 py-1.5 text-left text-[13px] hover:bg-hover" @click="add(hit.document.id)">
          {{ hit.document.title }}
        </button>
      </li>
    </ul>
  </section>
</template>
