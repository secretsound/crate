<script setup lang="ts">
import { ListChecks, Plus } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import PageHeader from '@/components/common/PageHeader.vue'
import NewChecklistDialog from '@/components/smart/NewChecklistDialog.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Progress from '@/components/ui/Progress.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDate } from '@/lib/format'
import { useChecklists } from '@/queries/smart'

const { t, locale } = useI18n()
const router = useRouter()
const query = useChecklists()
const creating = ref(false)
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8">
    <PageHeader :title="t('smart.checklists.title')" :subtitle="t('smart.checklists.subtitle')">
      <Button size="sm" @click="creating = true"><Plus /> {{ t('smart.checklists.new') }}</Button>
    </PageHeader>

    <div v-if="query.isPending.value" class="flex flex-col gap-2"><Skeleton v-for="i in 3" :key="i" class="h-20 rounded-xl" /></div>
    <EmptyState
      v-else-if="!query.data.value?.length"
      :icon="ListChecks"
      :title="t('smart.checklists.empty')"
      :description="t('smart.checklists.emptyBody')"
      class="rounded-xl border border-dashed border-border-strong"
    >
      <Button class="mt-4" size="sm" @click="creating = true"><Plus /> {{ t('smart.checklists.new') }}</Button>
    </EmptyState>
    <ul v-else class="flex flex-col gap-2">
      <li v-for="c in query.data.value" :key="c.id">
        <RouterLink
          :to="`/checklists/${c.id}`"
          class="block rounded-xl border border-border bg-card p-4 shadow-xs transition-colors hover:bg-hover"
          data-checklist
        >
          <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h3 class="text-sm font-semibold">{{ c.name }}</h3>
            <span class="text-xs text-muted-foreground">
              <template v-if="c.entity">{{ c.entity }}</template>
              <template v-if="c.entity && c.dueDate"> · </template>
              <template v-if="c.dueDate">{{ t('smart.checklists.dueOn', { date: formatDate(c.dueDate, locale) }) }}</template>
            </span>
            <span class="ml-auto text-xs tabular-nums text-muted-foreground">
              {{ t('smart.checklists.progress', { done: c.progress.done, total: c.progress.total }) }}
            </span>
          </div>
          <Progress
            class="mt-3"
            :value="c.progress.total ? c.progress.done / c.progress.total : 0"
            :tone="c.progress.total && c.progress.done === c.progress.total ? 'success' : 'primary'"
            :label="c.name"
          />
        </RouterLink>
      </li>
    </ul>

    <NewChecklistDialog v-model:open="creating" @created="(c) => router.push(`/checklists/${c.id}`)" />
  </div>
</template>
