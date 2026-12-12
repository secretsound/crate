<script setup lang="ts">
import { ChevronLeft, ChevronRight, CalendarDays } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import type { Document } from '@/api'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { useQueryParam } from '@/composables/useQueryState'
import { useFields } from '@/queries'
import {
  calendarEvents,
  formatMonthParam,
  monthCells,
  parseMonth,
  weekStartsOn,
  type CalendarEvent,
  type CalendarKind,
} from '@/lib/calendar'
import { formatDate } from '@/lib/format'
import { cn } from '@/lib/utils'

const props = defineProps<{
  docs: Document[]
  loading?: boolean
  loadingMore?: boolean
}>()

const { t, locale } = useI18n()
const router = useRouter()
const monthParam = useQueryParam('month')
const dayParam = useQueryParam('day')
const fieldQuery = useFields()

const dateFields = computed(() =>
  (fieldQuery.data.value ?? [])
    .filter((field) => field.type === 'date')
    .map((field) => ({ id: field.id, key: field.key, name: field.name })),
)

const today = computed(() => {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
})

const cursor = computed(() => parseMonth(monthParam.value))
const cells = computed(() => monthCells(cursor.value.year, cursor.value.month, weekStartsOn(locale.value)))
const title = computed(() =>
  new Intl.DateTimeFormat(locale.value, { month: 'long', year: 'numeric' }).format(new Date(cursor.value.year, cursor.value.month, 1)),
)
const weekdays = computed(() => {
  const start = weekStartsOn(locale.value)
  const fmt = new Intl.DateTimeFormat(locale.value, { weekday: 'short' })
  return Array.from({ length: 7 }, (_, i) => fmt.format(new Date(2023, 0, 1 + ((start + i) % 7))))
})

const events = computed(() => calendarEvents(props.docs, dateFields.value))
const byDay = computed(() => {
  const map = new Map<string, CalendarEvent[]>()
  for (const event of events.value) {
    const list = map.get(event.date)
    if (list) list.push(event)
    else map.set(event.date, [event])
  }
  return map
})

const selected = computed(() => (dayParam.value && /^\d{4}-\d{2}-\d{2}$/.test(dayParam.value) ? dayParam.value : undefined))

function kindsOn(date: string): Record<CalendarKind, boolean> {
  const found: Record<CalendarKind, boolean> = { document: false, due: false, expiry: false, date: false }
  for (const event of byDay.value.get(date) ?? []) found[event.kind] = true
  return found
}

function shift(delta: number) {
  const next = new Date(cursor.value.year, cursor.value.month + delta, 1)
  const value = formatMonthParam(next.getFullYear(), next.getMonth())
  monthParam.value = value
  if (selected.value && !selected.value.startsWith(value)) dayParam.value = undefined
}

function goToday() {
  const now = new Date()
  const value = formatMonthParam(now.getFullYear(), now.getMonth())
  monthParam.value = value
  if (selected.value && !selected.value.startsWith(value)) dayParam.value = undefined
}

function pick(date: string) {
  const [year, month] = date.split('-')
  const value = `${year}-${month}`
  if (value !== formatMonthParam(cursor.value.year, cursor.value.month)) monthParam.value = value
  dayParam.value = selected.value === date ? undefined : date
}

function kindLabel(event: CalendarEvent) {
  if (event.kind === 'document') return t('calendar.document')
  if (event.kind === 'due') return t('calendar.due')
  if (event.kind === 'expiry') return t('calendar.expiry')
  return event.fieldName || t('calendar.other')
}

function open(id: string) {
  void router.push(`/documents/${id}`)
}

const dayList = computed(() => {
  const day = selected.value
  if (!day) return []
  return [...(byDay.value.get(day) ?? [])].sort((a, b) => a.kind.localeCompare(b.kind) || a.title.localeCompare(b.title))
})
</script>

<template>
  <div data-testid="view-calendar" class="flex h-full min-h-0 flex-col overflow-y-auto px-4 pt-1 pb-24 md:px-6">
    <EmptyState v-if="!loading && !props.docs.length" :icon="CalendarDays" :title="t('calendar.empty')" :description="t('calendar.emptyBody')" />
    <template v-else>
      <div class="mb-3 flex flex-wrap items-center gap-2">
        <Button variant="outline" size="icon-lg" :aria-label="t('calendar.prev')" @click="shift(-1)"><ChevronLeft /></Button>
        <h2 class="min-w-40 text-center text-base font-semibold tracking-tight">{{ title }}</h2>
        <Button variant="outline" size="icon-lg" :aria-label="t('calendar.next')" @click="shift(1)"><ChevronRight /></Button>
        <Button variant="ghost" size="lg" class="ml-auto" @click="goToday">{{ t('calendar.today') }}</Button>
      </div>

      <div v-if="loading && !props.docs.length" class="grid grid-cols-7 gap-1">
        <Skeleton v-for="i in 35" :key="i" class="min-h-11 rounded-md" />
      </div>
      <template v-else>
        <div class="mb-1 grid grid-cols-7 gap-1" aria-hidden="true">
          <div v-for="name in weekdays" :key="name" class="py-1 text-center text-[11px] font-medium text-muted-foreground">{{ name }}</div>
        </div>
        <div class="grid grid-cols-7 gap-1" role="grid" :aria-label="title">
          <button
            v-for="cell in cells"
            :key="cell.date"
            type="button"
            role="gridcell"
            :aria-pressed="selected === cell.date"
            :aria-current="cell.date === today ? 'date' : undefined"
            :aria-label="formatDate(cell.date, locale)"
            :class="
              cn(
                'flex min-h-11 flex-col items-center justify-center gap-0.5 rounded-md px-0.5 text-sm tabular transition-colors',
                'hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring',
                cell.inMonth ? 'text-foreground' : 'text-muted-foreground/50',
                selected === cell.date && 'bg-primary/10 ring-2 ring-primary',
                selected !== cell.date && cell.date === today && 'ring-1 ring-border-strong',
              )
            "
            @click="pick(cell.date)"
          >
            <span>{{ Number(cell.date.slice(8)) }}</span>
            <span class="flex h-1.5 items-center gap-0.5">
              <span v-if="kindsOn(cell.date).document" class="size-1.5 rounded-full bg-primary" />
              <span v-if="kindsOn(cell.date).due" class="size-1.5 rounded-full bg-warning" />
              <span v-if="kindsOn(cell.date).expiry" class="size-1.5 rounded-full bg-destructive" />
              <span v-if="kindsOn(cell.date).date" class="size-1.5 rounded-full bg-foreground/40" />
            </span>
          </button>
        </div>

        <ul class="mt-4 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          <li class="inline-flex items-center gap-1.5"><span class="size-1.5 rounded-full bg-primary" /> {{ t('calendar.document') }}</li>
          <li class="inline-flex items-center gap-1.5"><span class="size-1.5 rounded-full bg-warning" /> {{ t('calendar.due') }}</li>
          <li class="inline-flex items-center gap-1.5"><span class="size-1.5 rounded-full bg-destructive" /> {{ t('calendar.expiry') }}</li>
          <li class="inline-flex items-center gap-1.5"><span class="size-1.5 rounded-full bg-foreground/40" /> {{ t('calendar.other') }}</li>
        </ul>

        <section v-if="selected" class="mt-4" :aria-label="formatDate(selected, locale)">
          <h3 class="mb-2 text-sm font-medium">{{ formatDate(selected, locale) }}</h3>
          <p v-if="!dayList.length" class="text-sm text-muted-foreground">{{ t('calendar.emptyDay') }}</p>
          <ul v-else class="divide-y divide-border rounded-lg border border-border bg-card">
            <li v-for="event in dayList" :key="`${event.docId}-${event.kind}-${event.date}`">
              <button
                type="button"
                class="flex min-h-11 w-full items-center gap-3 px-3 text-left hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
                @click="open(event.docId)"
              >
                <span class="w-28 shrink-0 truncate text-xs text-muted-foreground">{{ kindLabel(event) }}</span>
                <span class="min-w-0 flex-1 truncate text-sm">{{ event.title }}</span>
              </button>
            </li>
          </ul>
        </section>
        <p v-else class="mt-4 text-sm text-muted-foreground">{{ t('calendar.pickDay') }}</p>
        <div v-if="loadingMore" class="mt-4 flex items-center justify-center gap-2 text-xs text-muted-foreground">
          <Spinner /> {{ t('browse.loadingMore') }}
        </div>
      </template>
    </template>
  </div>
</template>
