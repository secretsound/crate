<script setup lang="ts">
import { Check, Copy, Languages, RefreshCw, Trash2 } from '@lucide/vue'
import { useMutation } from '@tanstack/vue-query'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError } from '@/api'
import { translations } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Progress from '@/components/ui/Progress.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { defaultTargetLanguage, languageLabel, TRANSLATE_LANGUAGES } from '@/lib/translate-langs'
import { notify, notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { sk, useDocumentTranslations, useTranslation } from '@/queries/smart'

const props = defineProps<{ docId: string; text: string }>()
const emit = defineEmits<{ copy: [] }>()
const { t, locale } = useI18n()

type View = 'original' | 'translation' | 'side'
const view = ref<View>('original')
const lang = ref(defaultTargetLanguage(locale.value))

const list = useDocumentTranslations(() => props.docId)
const state = computed(() => list.data.value?.state ?? 'available')
const all = computed(() => list.data.value?.translations ?? [])
const current = computed(() => all.value.find((x) => x.language === lang.value))
const busy = computed(() => current.value?.status === 'pending' || current.value?.status === 'running')
const ready = computed(() => current.value?.status === 'ready')

// Languages that already have a layer come first so they are easy to reopen.
const options = computed(() => {
  const have = new Set(all.value.map((x) => x.language))
  const codes = [...all.value.map((x) => x.language), ...TRANSLATE_LANGUAGES.filter((c) => !have.has(c))]
  return codes.map((code) => ({ code, label: languageLabel(code, locale.value) }))
})

const body = useTranslation(
  () => props.docId,
  () => (ready.value ? lang.value : undefined),
  () => current.value?.updatedAt,
)
const translated = computed(() => (ready.value ? (body.data.value?.content ?? '') : ''))

// Show the translation as soon as it finishes.
watch(
  () => [current.value?.language, current.value?.status] as const,
  ([l, status], [prevL, prevStatus]) => {
    if (status === 'ready' && l === prevL && (prevStatus === 'running' || prevStatus === 'pending')) view.value = 'translation'
    if (status !== 'ready' && view.value !== 'original') view.value = 'original'
  },
)
watch(lang, () => {
  if (!ready.value) view.value = 'original'
})
const failed = computed(() => current.value?.status === 'failed')

const start = useMutation({
  mutationFn: () => translations.start(props.docId, lang.value),
  onSuccess: () => queryClient.invalidateQueries({ queryKey: sk.translations(props.docId) }),
  onError: (err) => {
    const code = err instanceof ApiError ? err.code : ''
    notifyError(code === 'ai_unavailable' || code === 'cloud_refused' ? t('smart.translate.unavailable') : t('smart.translate.failed'), code ? undefined : err)
  },
})
const remove = useMutation({
  mutationFn: () => translations.remove(props.docId, lang.value),
  onSuccess: () => {
    view.value = 'original'
    return queryClient.invalidateQueries({ queryKey: sk.translations(props.docId) })
  },
  onError: (err) => notifyError(t('smart.translate.removeFailed'), err),
})

const views = computed(() => [
  { value: 'original' as const, label: t('smart.translate.viewOriginal') },
  { value: 'translation' as const, label: t('smart.translate.viewTranslation') },
  { value: 'side' as const, label: t('smart.translate.viewSide') },
])

const showOriginal = computed(() => view.value !== 'translation' || !ready.value)
const showTranslation = computed(() => ready.value && view.value !== 'original')

async function copy() {
  if (showTranslation.value && view.value === 'translation') {
    await navigator.clipboard.writeText(translated.value)
    notify(t('toasts.copied'))
    return
  }
  emit('copy')
}

const note = computed(() => {
  switch (state.value) {
    case 'disabled':
      return t('smart.translate.disabled')
    case 'unconfigured':
      return t('smart.translate.unconfigured')
    case 'excluded':
      return t('smart.translate.excluded')
    default:
      return ''
  }
})
// Existing layers stay readable when AI is later switched off.
const canStart = computed(() => state.value === 'available')
const showControls = computed(() => canStart.value || all.value.length > 0)
</script>

<template>
  <div>
    <div class="mb-4 flex flex-wrap items-center gap-2">
      <template v-if="showControls">
        <Languages class="size-4 text-muted-foreground" aria-hidden="true" />
        <select
          v-model="lang"
          class="h-8 rounded-lg border border-input bg-background px-2 text-sm"
          :aria-label="t('smart.translate.language')"
          data-testid="translate-language"
        >
          <option v-for="o in options" :key="o.code" :value="o.code">{{ o.label }}</option>
        </select>
        <Button
          v-if="canStart"
          variant="outline"
          size="sm"
          :disabled="busy || start.isPending.value"
          data-testid="translate-start"
          @click="start.mutate()"
        >
          <Spinner v-if="busy || start.isPending.value" />
          <RefreshCw v-else-if="ready || failed" />
          {{ busy ? t('smart.translate.running') : ready || failed ? t('smart.translate.again') : t('smart.translate.action') }}
        </Button>
        <Button v-if="current && !busy" variant="ghost" size="icon" :aria-label="t('smart.translate.remove')" :disabled="remove.isPending.value" @click="remove.mutate()">
          <Trash2 />
        </Button>
        <SegmentedControl v-if="ready" v-model="view" :options="views" :label="t('smart.translate.view')" size="sm" />
      </template>
      <p v-else class="text-sm text-muted-foreground" data-testid="translate-note">{{ note }}</p>
      <Button variant="outline" size="sm" class="ml-auto" @click="copy"><Copy /> {{ t('document.copyText') }}</Button>
    </div>

    <div v-if="busy" class="mb-4 space-y-1.5" data-testid="translate-progress">
      <Progress :value="(current?.progress ?? 0) / 100" :label="t('smart.translate.running')" />
      <p class="text-xs text-muted-foreground">{{ t('smart.translate.progress', { n: current?.progress ?? 0 }) }}</p>
    </div>
    <p v-else-if="failed" class="mb-4 text-sm text-destructive" role="alert">{{ t('smart.translate.failed') }} {{ current?.error }}</p>
    <p v-else-if="ready" class="mb-4 flex items-center gap-1.5 text-xs text-muted-foreground">
      <Check class="size-3.5 text-success" aria-hidden="true" />{{ t('smart.translate.searchable') }}
    </p>

    <div class="grid gap-6" :class="view === 'side' && ready ? 'lg:grid-cols-2' : ''">
      <div v-if="showOriginal">
        <p v-if="view === 'side'" class="mb-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">{{ t('smart.translate.viewOriginal') }}</p>
        <pre class="font-sans text-sm leading-relaxed whitespace-pre-wrap text-foreground/90" data-testid="original-text">{{ text }}</pre>
      </div>
      <div v-if="showTranslation">
        <p v-if="view === 'side'" class="mb-2 text-xs font-medium tracking-wide text-muted-foreground uppercase">{{ languageLabel(lang, locale) }}</p>
        <pre class="font-sans text-sm leading-relaxed whitespace-pre-wrap text-foreground/90" :lang="lang" data-testid="translated-text">{{ translated }}</pre>
      </div>
    </div>
  </div>
</template>
