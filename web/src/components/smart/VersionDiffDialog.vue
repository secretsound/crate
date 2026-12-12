<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ID } from '@/api'
import Dialog from '@/components/ui/Dialog.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { diffStats, diffWords } from '@/lib/text-diff'
import { useVersionText } from '@/queries/smart'

const props = defineProps<{ docId: ID; from: number; to: number }>()
const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()

const before = useVersionText(() => props.docId, () => (open.value ? props.from : undefined))
const after = useVersionText(() => props.docId, () => (open.value ? props.to : undefined))
const loading = computed(() => before.isPending.value || after.isPending.value)
const failed = computed(() => before.isError.value || after.isError.value)
const missing = computed(() => !loading.value && !failed.value && !(before.data.value?.available && after.data.value?.available))

const chunks = computed(() => (before.data.value?.available && after.data.value?.available ? diffWords(before.data.value.text, after.data.value.text) : []))
const stats = computed(() => diffStats(chunks.value))
const changed = computed(() => stats.value.added + stats.value.removed > 0)
</script>

<template>
  <Dialog v-model:open="open" :title="t('versions.compareTitle', { from: from, to: to })" :description="t('versions.compareHint')" size="xl">
    <div data-testid="version-diff">
      <div v-if="loading" class="space-y-2.5">
        <Skeleton v-for="i in 8" :key="i" class="h-3.5" :style="{ width: `${55 + ((i * 41) % 45)}%` }" />
      </div>
      <p v-else-if="failed" class="text-sm text-destructive" role="alert">{{ t('versions.compareFailed') }}</p>
      <p v-else-if="missing" class="text-sm text-muted-foreground" data-testid="version-diff-missing">{{ t('versions.compareMissing') }}</p>
      <template v-else>
        <div class="mb-3 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground" data-testid="version-diff-stats">
          <span class="inline-flex items-center gap-1.5"><span class="size-2.5 rounded-sm bg-success/30" aria-hidden="true" />{{ t('versions.added', { n: stats.added }) }}</span>
          <span class="inline-flex items-center gap-1.5"><span class="size-2.5 rounded-sm bg-destructive/30" aria-hidden="true" />{{ t('versions.removed', { n: stats.removed }) }}</span>
        </div>
        <p v-if="!changed" class="text-sm text-muted-foreground">{{ t('versions.noTextChanges') }}</p>
        <pre v-else class="font-sans text-sm leading-relaxed whitespace-pre-wrap text-foreground/90"><template v-for="(c, i) in chunks" :key="i"><ins
              v-if="c.type === 'add'"
              class="rounded-sm bg-success/20 text-foreground no-underline"
            >{{ c.text }}</ins><del
              v-else-if="c.type === 'del'"
              class="rounded-sm bg-destructive/20 text-foreground/80 line-through decoration-destructive/60"
            >{{ c.text }}</del><template v-else>{{ c.text }}</template>{{ ' ' }}</template></pre>
      </template>
    </div>
  </Dialog>
</template>
