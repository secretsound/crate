<script setup lang="ts">
import { CalendarCheck2, RefreshCw } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { gaps, type GapState } from '@/api/smart'
import PageHeader from '@/components/common/PageHeader.vue'
import GapRow from '@/components/smart/GapRow.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { notify, notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { sk, useGaps } from '@/queries/smart'

const { t } = useI18n()
const tab = ref<GapState>('open')
const query = useGaps(tab)
const counts = computed(() => query.data.value?.counts)
const items = computed(() => query.data.value?.items ?? [])

const options = computed(() =>
  (['open', 'snoozed', 'dismissed', 'resolved'] as const).map((value) => ({
    value,
    label: `${t(`smart.gaps.state.${value}`)}${counts.value ? ` ${counts.value[value]}` : ''}`,
  })),
)

const scanning = ref(false)
async function scan() {
  scanning.value = true
  try {
    const res = await gaps.scan()
    await queryClient.invalidateQueries({ queryKey: sk.gapsAll })
    notify(res.found ? t('smart.gaps.scanFound', { count: res.found }, res.found) : t('smart.gaps.scanNone'))
  } catch (err) {
    notifyError(t('smart.gaps.scanFailed'), err)
  } finally {
    scanning.value = false
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8">
    <PageHeader :title="t('smart.gaps.title')" :subtitle="t('smart.gaps.subtitle')">
      <Button variant="outline" size="sm" :loading="scanning" @click="scan"><RefreshCw /> {{ t('smart.gaps.scan') }}</Button>
    </PageHeader>

    <SegmentedControl v-model="tab" :options="options" :label="t('smart.gaps.filter')" class="mb-4" />

    <div v-if="query.isPending.value" class="flex flex-col gap-2"><Skeleton v-for="i in 3" :key="i" class="h-16 rounded-xl" /></div>
    <EmptyState
      v-else-if="!items.length"
      :icon="CalendarCheck2"
      :title="t(`smart.gaps.empty.${tab}`)"
      :description="tab === 'open' ? t('smart.gaps.emptyBody') : undefined"
      class="rounded-xl border border-dashed border-border-strong"
    />
    <ul v-else class="flex flex-col gap-2">
      <GapRow v-for="gap in items" :key="gap.id" :gap="gap" />
    </ul>
    <p class="mt-6 text-xs text-muted-foreground">{{ t('smart.gaps.how') }}</p>
  </div>
</template>
