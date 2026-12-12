<script setup lang="ts">
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ai, type Suggestion } from '@/api/ai'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Tip from '@/components/ui/Tip.vue'
import { qk } from '@/queries/keys'
import { notifyError } from '@/lib/notify'

const props = defineProps<{ documentId: string }>()
const { t } = useI18n()
const qc = useQueryClient()
const busy = ref(false)
const started = Date.now()

const query = useQuery({
  queryKey: computed(() => qk.suggestions(props.documentId)),
  queryFn: async () => (await ai.suggestions(props.documentId)).items,
  refetchInterval: (q) => {
    const items = q.state.data
    if (items && items.length > 0) return false
    if (Date.now() - started > 32_000) return false
    return 4000
  },
})

const items = computed(() => query.data.value ?? [])

function fieldLabel(item: Suggestion): string {
  switch (item.field) {
    case 'title':
      return t('ai.fields.title')
    case 'documentDate':
      return t('ai.fields.documentDate')
    case 'correspondent':
      return t('ai.fields.correspondent')
    case 'documentType':
      return t('ai.fields.documentType')
    case 'tags':
      return t('ai.fields.tags')
    default:
      for (const kind of ['tag', 'entity', 'folder']) if (item.field.startsWith(`${kind}:`)) return t(`ai.fields.${kind}`)
      if (item.field.startsWith('correspondent:')) return t('ai.fields.correspondent')
      if (item.field.startsWith('documentType:')) return t('ai.fields.documentType')
      return item.field.startsWith('field:') ? item.field.slice(6) : item.field
  }
}

/** Where a suggestion came from: a similarity match, the language model, or a proposal for something new. */
function sourceOf(item: Suggestion): 'new' | 'matched' | 'ai' | null {
  if (item.isNew) return 'new'
  if (item.source === 'embedding') return 'matched'
  if (item.source === 'llm' && item.target) return 'ai'
  return null
}

function scoreTip(item: Suggestion): string {
  const kind = sourceOf(item)
  if (!kind) return ''
  const score = item.confidence != null ? t('ai.chip.score', { score: Math.round(item.confidence * 100) }) : ''
  return [t(`ai.chip.${kind}Tip`), score].filter(Boolean).join(' ')
}

/** "Accept all" leaves proposals for new options alone: those are accepted one at a time. */
const acceptable = computed(() => items.value.filter((item) => !item.isNew))

async function refresh() {
  await qc.invalidateQueries({ queryKey: qk.suggestions(props.documentId) })
  await qc.invalidateQueries({ queryKey: qk.document(props.documentId) })
  await qc.invalidateQueries({ queryKey: qk.documents })
}

async function accept(fields: string[]) {
  busy.value = true
  try {
    const res = await ai.applySuggestions(props.documentId, fields)
    if (res.document) qc.setQueryData(qk.document(props.documentId), res.document)
    await refresh()
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  } finally {
    busy.value = false
  }
}

async function dismiss(item: Suggestion) {
  busy.value = true
  try {
    await ai.dismissSuggestions(props.documentId, [item.field])
    await refresh()
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="items.length" class="flex flex-col gap-2" data-testid="suggestion-chips">
    <div class="flex items-center justify-between gap-2">
      <h2 class="text-xs font-medium text-muted-foreground">{{ t('ai.suggestions') }}</h2>
      <Button size="sm" variant="ghost" :disabled="busy || !acceptable.length" @click="accept(acceptable.map((item) => item.field))">{{ t('ai.acceptAll') }}</Button>
    </div>
    <ul class="flex flex-col gap-1.5">
      <li v-for="item in items" :key="item.field" class="flex items-center gap-2 rounded-lg border border-border bg-muted/40 px-2.5 py-1.5">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
            <span>{{ fieldLabel(item) }}</span>
            <Tip v-if="sourceOf(item)" :content="scoreTip(item)">
              <Badge
                :variant="sourceOf(item) === 'new' ? 'warning' : sourceOf(item) === 'matched' ? 'success' : 'accent'"
                class="px-1 py-0 text-[10px]"
                :data-testid="`chip-source-${sourceOf(item)}`"
                tabindex="0"
              >
                {{ t(`ai.chip.${sourceOf(item)}`) }}
              </Badge>
            </Tip>
          </div>
          <div class="truncate text-sm">{{ item.label }}</div>
        </div>
        <Button size="sm" variant="outline" :disabled="busy" @click="accept([item.field])">{{ t('ai.accept') }}</Button>
        <Button size="sm" variant="ghost" :disabled="busy" @click="dismiss(item)">{{ t('ai.dismiss') }}</Button>
      </li>
    </ul>
  </div>
</template>
