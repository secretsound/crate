<script setup lang="ts">
import { ArrowRight, CalendarRange } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Button from '@/components/ui/Button.vue'
import { reviewYear } from '@/lib/year-review'

/** Points at last year's review in December and January. */
const { t } = useI18n()
const router = useRouter()
const year = reviewYear(new Date())
</script>

<template>
  <section v-if="year" class="rounded-xl border border-border bg-card p-4 shadow-xs" aria-labelledby="year-title" data-home-year>
    <div class="flex items-center gap-2.5">
      <div class="flex size-8 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><CalendarRange class="size-4" /></div>
      <h2 id="year-title" class="text-[15px] font-semibold tracking-tight">{{ t('smart.year.cardTitle', { year }) }}</h2>
    </div>
    <p class="mt-2 text-sm text-muted-foreground">{{ t('smart.year.cardBody') }}</p>
    <Button variant="outline" size="sm" class="mt-3 w-full" @click="router.push(`/year-in-review/${year}`)">
      {{ t('smart.year.cardAction') }} <ArrowRight class="size-3.5" />
    </Button>
  </section>
</template>
