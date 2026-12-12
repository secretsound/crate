<script setup lang="ts">
import { BellOff, CalendarX2, Check, EyeOff, RefreshCcw, Undo2 } from '@lucide/vue'
import { DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { gaps, type Gap } from '@/api/smart'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/DropdownMenuItem.vue'
import { formatDate } from '@/lib/format'
import { gapTitle } from '@/lib/gap-text'
import { notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { sk } from '@/queries/smart'

const props = defineProps<{ gap: Gap }>()
const { t, locale } = useI18n()
const busy = ref(false)

const title = computed(() => gapTitle(props.gap, t, locale.value))
const detail = computed(() => {
  const g = props.gap
  const parts: string[] = []
  if (g.kind === 'renewal') {
    parts.push(t('smart.gaps.renewalDetail', { field: g.data.fieldName || t('smart.gaps.expiry'), date: formatDate(g.expectedDate, locale.value) }))
  } else {
    if (g.cadence) parts.push(t(`smart.gaps.cadence.${g.cadence}`))
    parts.push(t('smart.gaps.onFile', { count: g.data.present ?? 0 }, g.data.present ?? 0))
  }
  if (g.state === 'snoozed' && g.snoozedUntil) parts.push(t('smart.gaps.snoozedUntil', { date: formatDate(g.snoozedUntil, locale.value) }))
  if (g.state === 'resolved' && g.resolvedAt) parts.push(t('smart.gaps.resolvedOn', { date: formatDate(g.resolvedAt, locale.value) }))
  return parts.join(' · ')
})
const stateTone = computed(() => (props.gap.state === 'resolved' ? 'success' : 'neutral'))

async function run(action: () => Promise<unknown>) {
  busy.value = true
  try {
    await action()
    await queryClient.invalidateQueries({ queryKey: sk.gapsAll })
  } catch (err) {
    notifyError(t('smart.gaps.actionFailed'), err)
  } finally {
    busy.value = false
  }
}

const snoozeOptions = [
  { days: 7, label: 'smart.gaps.snooze7' },
  { days: 30, label: 'smart.gaps.snooze30' },
  { days: 90, label: 'smart.gaps.snooze90' },
]
</script>

<template>
  <li class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border border-border bg-card p-3 shadow-xs" data-gap>
    <div
      class="flex size-9 shrink-0 items-center justify-center rounded-lg"
      :class="gap.kind === 'renewal' ? 'bg-warning-soft text-warning' : 'bg-primary-soft text-primary-text'"
    >
      <RefreshCcw v-if="gap.kind === 'renewal'" class="size-4" />
      <CalendarX2 v-else class="size-4" />
    </div>
    <div class="min-w-0 flex-1 basis-64">
      <div class="flex flex-wrap items-center gap-2">
        <h3 class="text-sm font-medium">{{ title }}</h3>
        <Badge v-if="gap.state !== 'open'" :variant="stateTone === 'success' ? 'success' : 'outline'">{{ t(`smart.gaps.state.${gap.state}`) }}</Badge>
      </div>
      <p class="mt-0.5 text-xs text-muted-foreground">
        {{ detail }}
        <template v-if="gap.data.lastDocId">
          ·
          <RouterLink :to="`/documents/${gap.data.lastDocId}`" class="underline-offset-2 hover:underline">{{ t('smart.gaps.latest') }}</RouterLink>
        </template>
      </p>
    </div>
    <div class="flex items-center gap-1">
      <template v-if="gap.state === 'open'">
        <DropdownMenuRoot>
          <DropdownMenuTrigger as-child>
            <Button variant="ghost" size="sm" :disabled="busy"><BellOff /> {{ t('smart.gaps.snooze') }}</Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem v-for="o in snoozeOptions" :key="o.days" @select="run(() => gaps.snooze(gap.id, o.days))">
              {{ t(o.label) }}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenuRoot>
        <Button variant="ghost" size="sm" :disabled="busy" @click="run(() => gaps.dismiss(gap.id))"><EyeOff /> {{ t('smart.gaps.dismiss') }}</Button>
      </template>
      <Button v-else-if="gap.state === 'snoozed' || gap.state === 'dismissed'" variant="ghost" size="sm" :disabled="busy" @click="run(() => gaps.reopen(gap.id))">
        <Undo2 /> {{ t('smart.gaps.reopen') }}
      </Button>
      <span v-else class="inline-flex items-center gap-1 px-2 text-xs text-success"><Check class="size-3.5" /> {{ t('smart.gaps.state.resolved') }}</span>
    </div>
  </li>
</template>
