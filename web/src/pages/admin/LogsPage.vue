<script setup lang="ts">
import { useDebounceFn } from '@vueuse/core'
import { ArrowDownToLine, Download, Eraser, Pause, Play } from '@lucide/vue'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type LogEntry, type LogLevel } from '@/api'
import PageHeader from '@/components/common/PageHeader.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { notifyError } from '@/lib/notify'
import { logMatches, mergeLogs } from '@/lib/reliability'
import { cn } from '@/lib/utils'

const { t } = useI18n()

const level = ref<LogLevel>('info')
const text = ref('')
const query = ref('')
const follow = ref(true)
const entries = ref<LogEntry[]>([])
const capacity = ref(0)
const connected = ref(false)
const loading = ref(true)
const stick = ref(true)
const scroller = ref<HTMLElement>()

const levels: LogLevel[] = ['debug', 'info', 'warn', 'error']
const downloadUrl = computed(() => reliability.logsDownloadUrl({ level: level.value, q: query.value || undefined }))
const lastSeq = () => entries.value[entries.value.length - 1]?.seq ?? 0

let source: EventSource | null = null
let abort: AbortController | null = null

const setQuery = useDebounceFn((v: string) => (query.value = v.trim()), 300)
watch(text, (v) => void setQuery(v))

function scrollToEnd() {
  if (!stick.value) return
  void nextTick(() => {
    const el = scroller.value
    if (el) el.scrollTop = el.scrollHeight
  })
}

function onScroll() {
  const el = scroller.value
  if (!el) return
  stick.value = el.scrollHeight - el.scrollTop - el.clientHeight < 24
}

function closeStream() {
  source?.close()
  source = null
  connected.value = false
}

function openStream() {
  closeStream()
  if (!follow.value) return
  source = new EventSource(reliability.logsStreamUrl({ level: level.value, q: query.value || undefined, after: lastSeq() }), { withCredentials: true })
  source.onopen = () => (connected.value = true)
  source.onerror = () => (connected.value = false)
  source.addEventListener('log', (ev) => {
    try {
      const e = JSON.parse((ev as MessageEvent<string>).data) as LogEntry
      if (!logMatches(e, level.value, query.value)) return
      entries.value = mergeLogs(entries.value, [e], 2000)
      scrollToEnd()
    } catch {
      /* ignore a malformed line */
    }
  })
}

async function load() {
  abort?.abort()
  abort = new AbortController()
  loading.value = true
  closeStream()
  try {
    const res = await reliability.logs({ level: level.value, q: query.value || undefined, limit: 500 }, abort.signal)
    entries.value = res.entries
    capacity.value = res.capacity
    stick.value = true
    scrollToEnd()
    openStream()
  } catch (err) {
    if ((err as Error)?.name !== 'AbortError') notifyError(t('reliability.logsLoadFailed'), err)
  } finally {
    loading.value = false
  }
}

watch([level, query], () => void load())
watch(follow, () => {
  if (follow.value) {
    stick.value = true
    openStream()
    scrollToEnd()
  } else {
    closeStream()
  }
})

onMounted(load)
onBeforeUnmount(() => {
  closeStream()
  abort?.abort()
})

const levelClass = (l: string) =>
  cn(
    'w-12 shrink-0 font-semibold',
    l === 'ERROR' && 'text-destructive',
    l === 'WARN' && 'text-warning',
    l === 'INFO' && 'text-primary-text',
    l === 'DEBUG' && 'text-subtle-foreground',
  )

function clock(iso: string) {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleTimeString(undefined, { hour12: false }) + '.' + String(d.getMilliseconds()).padStart(3, '0')
}
</script>

<template>
  <div class="mx-auto flex w-full max-w-6xl flex-col px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('admin.logsTitle')" :subtitle="t('admin.logsSubtitle')">
      <Button variant="outline" size="sm" as="a" :href="downloadUrl" download><Download /> {{ t('reliability.logsDownload') }}</Button>
    </PageHeader>

    <div class="mb-3 flex flex-wrap items-end gap-x-4 gap-y-3">
      <div class="space-y-1.5">
        <Label for="log-level">{{ t('reliability.logsLevel') }}</Label>
        <select id="log-level" v-model="level" class="h-9 rounded-lg border border-input bg-background px-2 text-sm">
          <option v-for="l in levels" :key="l" :value="l">{{ t(`reliability.level_${l}`) }}</option>
        </select>
      </div>
      <div class="min-w-48 flex-1 space-y-1.5">
        <Label for="log-text">{{ t('reliability.logsFilter') }}</Label>
        <Input id="log-text" v-model="text" type="search" :placeholder="t('reliability.logsFilterPlaceholder')" spellcheck="false" autocomplete="off" />
      </div>
      <div class="flex h-9 items-center gap-2">
        <Switch id="log-follow" v-model="follow" />
        <Label for="log-follow">{{ t('reliability.logsFollow') }}</Label>
      </div>
      <Button variant="subtle" size="sm" @click="entries = []"><Eraser /> {{ t('reliability.logsClear') }}</Button>
    </div>

    <div class="relative overflow-hidden rounded-xl border border-border bg-card shadow-xs">
      <div
        ref="scroller"
        role="log"
        aria-live="off"
        tabindex="0"
        :aria-label="t('admin.logsTitle')"
        class="h-[60vh] min-h-72 overflow-auto p-2 font-mono text-xs leading-5 outline-none focus-visible:ring-2 focus-visible:ring-ring"
        data-testid="log-console"
        @scroll.passive="onScroll"
      >
        <p v-if="!loading && !entries.length" class="p-4 text-center font-sans text-sm text-muted-foreground">{{ t('reliability.logsEmpty') }}</p>
        <div v-for="e in entries" :key="e.seq" class="flex gap-2 rounded px-1.5 py-px hover:bg-hover">
          <time class="shrink-0 text-subtle-foreground tabular" :datetime="e.time">{{ clock(e.time) }}</time>
          <span :class="levelClass(e.level)">{{ e.level }}</span>
          <span class="min-w-0 flex-1 break-words whitespace-pre-wrap">
            {{ e.msg }}<span v-if="e.attrs" class="ml-2 text-muted-foreground">{{ e.attrs }}</span>
          </span>
        </div>
      </div>
      <Button v-if="!stick && follow" size="sm" variant="secondary" class="absolute right-4 bottom-4 shadow-md" @click="((stick = true), scrollToEnd())">
        <ArrowDownToLine /> {{ t('reliability.logsJump') }}
      </Button>
    </div>

    <p class="mt-2 flex items-center gap-1.5 text-xs text-muted-foreground tabular" role="status">
      <component :is="follow ? Play : Pause" class="size-3" />
      {{ follow ? (connected ? t('reliability.logsLive') : t('reliability.logsConnecting')) : t('reliability.logsPaused') }}
      · {{ t('reliability.logsCount', { count: entries.length, capacity }) }}
    </p>
  </div>
</template>
