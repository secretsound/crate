<script setup lang="ts">
import { ArrowRight, CalendarX2 } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Button from '@/components/ui/Button.vue'
import { gapTitle } from '@/lib/gap-text'
import { useGaps } from '@/queries/smart'

const { t, locale } = useI18n()
const router = useRouter()
const query = useGaps('open')
const items = computed(() => query.data.value?.items ?? [])
const total = computed(() => query.data.value?.counts.open ?? 0)
</script>

<template>
  <section v-if="total > 0" class="rounded-xl border border-border bg-card p-4 shadow-xs" aria-labelledby="gaps-title" data-home-gaps>
    <div class="flex items-center gap-2.5">
      <div class="flex size-8 items-center justify-center rounded-lg bg-warning-soft text-warning"><CalendarX2 class="size-4" /></div>
      <h2 id="gaps-title" class="text-[15px] font-semibold tracking-tight">{{ t('smart.gaps.cardTitle') }}</h2>
    </div>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('smart.gaps.cardBody', { count: total }, total) }}</p>
    <ul class="mt-2 space-y-1.5">
      <li v-for="gap in items.slice(0, 3)" :key="gap.id" class="truncate text-[13px]" :title="gapTitle(gap, t, locale)">
        {{ gapTitle(gap, t, locale) }}
      </li>
    </ul>
    <Button variant="outline" size="sm" class="mt-3 w-full" as="a" :href="router.resolve('/gaps').href" @click.prevent="router.push('/gaps')">
      {{ t('smart.gaps.review') }} <ArrowRight class="size-3.5" />
    </Button>
  </section>
</template>
