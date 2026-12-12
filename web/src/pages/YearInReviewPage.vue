<script setup lang="ts">
import { CalendarRange, ChevronLeft, ChevronRight } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import PageHeader from '@/components/common/PageHeader.vue'
import MonthBars from '@/components/smart/MonthBars.vue'
import RankedBars from '@/components/smart/RankedBars.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDate, formatNumber } from '@/lib/format'
import { monthNames } from '@/lib/year-review'
import { useYearInReview } from '@/queries/smart'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const thisYear = new Date().getFullYear()
const year = computed(() => {
  const n = Number(route.params.year)
  return Number.isInteger(n) && n >= 1970 && n <= thisYear + 1 ? n : thisYear
})
const query = useYearInReview(year)
const review = computed(() => query.data.value)

function go(delta: number) {
  void router.push(`/year-in-review/${year.value + delta}`)
}

const busiest = computed(() => {
  const r = review.value
  if (!r?.busiestMonth) return ''
  return monthNames(locale.value, 'long')[r.busiestMonth - 1] ?? ''
})
const streak = computed(() => review.value?.longestStreak)

function money(amount: number, currency: string): string {
  try {
    return new Intl.NumberFormat(locale.value, currency ? { style: 'currency', currency } : { maximumFractionDigits: 2 }).format(amount)
  } catch {
    return `${formatNumber(amount, locale.value)} ${currency}`.trim()
  }
}
const spend = computed(() => review.value?.spend ?? null)
const fmtMoney = (v: number) => money(v, spend.value?.currency ?? '')
const spendRows = (rows: { name: string; amount: number; count: number }[]) =>
  rows.map((r) => ({ name: r.name, value: r.amount, text: fmtMoney(r.amount) }))
const countRows = (rows: { name: string; count: number }[]) =>
  rows.map((r) => ({ name: r.name, value: r.count, text: formatNumber(r.count, locale.value) }))
</script>

<template>
  <div class="mx-auto w-full max-w-4xl px-4 py-6 md:px-8" data-year-review>
    <PageHeader :title="t('smart.year.title', { year })" :subtitle="t('smart.year.subtitle')">
      <Button variant="outline" size="icon-sm" :aria-label="t('smart.year.previous')" @click="go(-1)"><ChevronLeft /></Button>
      <span class="min-w-12 text-center text-sm font-medium tabular-nums">{{ year }}</span>
      <Button variant="outline" size="icon-sm" :aria-label="t('smart.year.next')" :disabled="year >= thisYear" @click="go(1)"><ChevronRight /></Button>
    </PageHeader>

    <div v-if="query.isPending.value" class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4"><Skeleton v-for="i in 4" :key="i" class="h-24 rounded-xl" /></div>
    <EmptyState
      v-else-if="!review || (!review.documentsAdded && !review.spend)"
      :icon="CalendarRange"
      :title="t('smart.year.empty', { year })"
      :description="t('smart.year.emptyBody')"
      class="rounded-xl border border-dashed border-border-strong"
    />
    <template v-else>
      <section class="grid grid-cols-2 gap-3 lg:grid-cols-4" aria-label="Highlights">
        <div class="rounded-xl border border-border bg-card p-4 shadow-xs">
          <div class="text-3xl font-semibold tracking-tight tabular-nums">{{ formatNumber(review.documentsAdded, locale) }}</div>
          <div class="mt-1 text-xs text-muted-foreground">{{ t('smart.year.added') }}</div>
        </div>
        <div class="rounded-xl border border-border bg-card p-4 shadow-xs">
          <div class="text-3xl font-semibold tracking-tight">{{ busiest || '–' }}</div>
          <div class="mt-1 text-xs text-muted-foreground">
            {{ busiest ? t('smart.year.busiest', { count: review.byMonth[review.busiestMonth - 1] ?? 0 }) : t('smart.year.busiestNone') }}
          </div>
        </div>
        <div class="rounded-xl border border-border bg-card p-4 shadow-xs">
          <div class="text-3xl font-semibold tracking-tight tabular-nums">{{ streak?.days ?? 0 }}</div>
          <div class="mt-1 text-xs text-muted-foreground">
            {{ t('smart.year.streak') }}
            <template v-if="streak?.from"> · {{ formatDate(streak.from, locale, 'short') }}–{{ formatDate(streak.to, locale, 'short') }}</template>
          </div>
        </div>
        <div class="rounded-xl border border-border bg-card p-4 shadow-xs">
          <div class="text-3xl font-semibold tracking-tight tabular-nums">{{ review.gapsResolved }}</div>
          <div class="mt-1 text-xs text-muted-foreground">{{ t('smart.year.gapsResolved') }}</div>
        </div>
      </section>

      <section class="mt-4 rounded-xl border border-border bg-card p-4 shadow-xs">
        <h2 class="text-sm font-semibold tracking-tight">{{ t('smart.year.byMonth') }}</h2>
        <p class="mt-0.5 text-xs text-muted-foreground">{{ t('smart.year.activeDays', { count: review.activeDays }, review.activeDays) }}</p>
        <MonthBars class="mt-3" :values="review.byMonth" :label="t('smart.year.byMonth')" :format="(v) => t('smart.year.docCount', { count: v }, v)" :locale="locale" />
      </section>

      <div class="mt-4 grid gap-4 md:grid-cols-2">
        <section class="rounded-xl border border-border bg-card p-4 shadow-xs">
          <h2 class="mb-3 text-sm font-semibold tracking-tight">{{ t('smart.year.topSenders') }}</h2>
          <RankedBars v-if="review.topSenders.length" :rows="countRows(review.topSenders)" />
          <p v-else class="text-sm text-muted-foreground">{{ t('smart.year.noSenders') }}</p>
        </section>
        <section class="rounded-xl border border-border bg-card p-4 shadow-xs">
          <h2 class="mb-3 text-sm font-semibold tracking-tight">{{ t('smart.year.topKinds') }}</h2>
          <RankedBars v-if="review.topKinds.length" :rows="countRows(review.topKinds)" />
          <p v-else class="text-sm text-muted-foreground">{{ t('smart.year.noKinds') }}</p>
        </section>
      </div>

      <section class="mt-4 rounded-xl border border-border bg-card p-4 shadow-xs" data-year-spend>
        <h2 class="text-sm font-semibold tracking-tight">{{ t('smart.year.spend') }}</h2>
        <template v-if="spend">
          <div class="mt-1 flex flex-wrap items-baseline gap-x-3">
            <span class="text-3xl font-semibold tracking-tight tabular-nums">{{ fmtMoney(spend.total) }}</span>
            <span class="text-xs text-muted-foreground">{{ t('smart.year.spendDocs', { count: spend.documents }, spend.documents) }}</span>
          </div>
          <p v-if="spend.currencies.length > 1" class="mt-1 text-xs text-muted-foreground">
            {{ t('smart.year.otherCurrencies', { list: spend.currencies.slice(1).map((c) => money(c.amount, c.currency)).join(', ') }) }}
          </p>
          <MonthBars class="mt-3" :values="spend.byMonth" :label="t('smart.year.spendByMonth')" :format="fmtMoney" :locale="locale" tone="success" />
          <div class="mt-5 grid gap-5 md:grid-cols-3">
            <div>
              <h3 class="mb-2 text-xs font-medium text-muted-foreground">{{ t('smart.year.byCategory') }}</h3>
              <RankedBars v-if="spend.byCategory.length" :rows="spendRows(spend.byCategory)" tone="success" />
              <p v-else class="text-sm text-muted-foreground">{{ t('smart.year.noTags') }}</p>
            </div>
            <div>
              <h3 class="mb-2 text-xs font-medium text-muted-foreground">{{ t('smart.year.byKind') }}</h3>
              <RankedBars v-if="spend.byKind.length" :rows="spendRows(spend.byKind)" tone="success" />
              <p v-else class="text-sm text-muted-foreground">–</p>
            </div>
            <div>
              <h3 class="mb-2 text-xs font-medium text-muted-foreground">{{ t('smart.year.bySender') }}</h3>
              <RankedBars v-if="spend.bySender.length" :rows="spendRows(spend.bySender)" tone="success" />
              <p v-else class="text-sm text-muted-foreground">–</p>
            </div>
          </div>
        </template>
        <p v-else class="mt-2 text-sm text-muted-foreground">{{ t('smart.year.noSpend') }}</p>
      </section>
      <p class="mt-6 text-xs text-muted-foreground">{{ t('smart.year.how') }}</p>
    </template>
  </div>
</template>
