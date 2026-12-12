<script setup lang="ts">
import { ChevronDown, ChevronUp, RefreshCw, Sparkles } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api'
import { facts } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatRelative } from '@/lib/format'
import { notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { sk, useDocumentFacts } from '@/queries/smart'

const props = defineProps<{ docId: string }>()
const { t, locale } = useI18n()
const query = useDocumentFacts(() => props.docId)
const data = computed(() => query.data.value)

const STORAGE_KEY = 'crate.keyFacts.collapsed'
const collapsed = ref(false)
try {
  collapsed.value = localStorage.getItem(STORAGE_KEY) === '1'
} catch {
  /* storage can be unavailable; the card just starts open */
}
watch(collapsed, (v) => {
  try {
    localStorage.setItem(STORAGE_KEY, v ? '1' : '0')
  } catch {
    /* ignore */
  }
})

const running = ref(false)
async function regenerate() {
  running.value = true
  try {
    const res = await facts.regenerate(props.docId)
    queryClient.setQueryData(sk.facts(props.docId), res)
  } catch (err) {
    const noText = err instanceof ApiError && err.code === 'no_text'
    notifyError(noText ? t('smart.facts.noText') : t('smart.facts.failed'), noText ? undefined : err)
  } finally {
    running.value = false
  }
}

const note = computed(() => {
  switch (data.value?.state) {
    case 'disabled':
      return { title: t('smart.facts.disabledTitle'), body: t('smart.facts.disabledBody') }
    case 'unconfigured':
      return { title: t('smart.facts.unconfiguredTitle'), body: t('smart.facts.unconfiguredBody') }
    case 'excluded':
      return { title: t('smart.facts.excludedTitle'), body: t('smart.facts.excludedBody') }
    case 'empty':
      return { title: t('smart.facts.emptyTitle'), body: t('smart.facts.emptyBody') }
    default:
      return null
  }
})
</script>

<template>
  <section class="shrink-0 border-b border-border bg-surface px-3 py-2.5 md:px-4" :aria-label="t('smart.facts.title')" data-key-facts>
    <div class="flex items-center gap-2">
      <Sparkles class="size-4 shrink-0 text-primary-text" aria-hidden="true" />
      <h2 class="text-[13px] font-semibold tracking-tight">{{ t('smart.facts.title') }}</h2>
      <p v-if="data?.generatedAt && !collapsed" class="hidden truncate text-xs text-muted-foreground sm:block">
        {{ t('smart.facts.generatedBy', { model: data.model || 'AI', when: formatRelative(data.generatedAt, locale) }) }}
      </p>
      <div class="ml-auto flex items-center gap-1">
        <Button v-if="data?.canGenerate && data.state === 'ready'" variant="ghost" size="sm" :loading="running" @click="regenerate">
          <RefreshCw /> {{ t('smart.facts.regenerate') }}
        </Button>
        <Button
          variant="subtle"
          size="icon-sm"
          :aria-label="collapsed ? t('smart.facts.expand') : t('smart.facts.collapse')"
          :aria-expanded="!collapsed"
          @click="collapsed = !collapsed"
        >
          <ChevronDown v-if="collapsed" /><ChevronUp v-else />
        </Button>
      </div>
    </div>

    <div v-if="!collapsed" class="mt-2 max-h-48 overflow-y-auto scrollbar-thin">
      <div v-if="query.isPending.value" class="space-y-2"><Skeleton class="h-4 w-3/4" /><Skeleton class="h-4 w-1/2" /></div>
      <template v-else-if="data">
        <p v-if="data.summary" class="max-w-3xl text-sm leading-relaxed text-foreground/90">{{ data.summary }}</p>
        <dl v-if="data.facts.length" class="mt-2 grid gap-x-6 gap-y-1.5 [grid-template-columns:repeat(auto-fill,minmax(11rem,1fr))]">
          <div v-for="fact in data.facts" :key="fact.label" class="min-w-0">
            <dt class="truncate text-xs text-muted-foreground">{{ fact.label }}</dt>
            <dd class="truncate text-sm font-medium" :title="fact.value">{{ fact.value }}</dd>
          </div>
        </dl>
        <div v-if="note" class="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg bg-muted/60 px-3 py-2" :class="!data.facts.length && 'mt-0'">
          <div class="min-w-0 flex-1 basis-64">
            <p class="text-[13px] font-medium">{{ note.title }}</p>
            <p class="text-[13px] text-muted-foreground">{{ note.body }}</p>
          </div>
          <Button v-if="data.canGenerate" size="sm" variant="secondary" :loading="running" @click="regenerate">
            <Sparkles /> {{ running ? t('smart.facts.generating') : t('smart.facts.generate') }}
          </Button>
        </div>
      </template>
    </div>
  </section>
</template>
