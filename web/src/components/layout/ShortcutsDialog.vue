<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Dialog from '@/components/ui/Dialog.vue'
import Kbd from '@/components/ui/Kbd.vue'
import { useUi } from '@/stores/ui'
import { modKey } from '@/lib/utils'

const { t } = useI18n()
const ui = useUi()

const groups: { title: string; items: { keys: string[]; label: string; seq?: boolean }[] }[] = [
  {
    title: 'shortcuts.general',
    items: [
      { keys: [modKey(), 'K'], label: 'shortcuts.palette' },
      { keys: ['/'], label: 'shortcuts.search' },
      { keys: ['U'], label: 'shortcuts.upload' },
      { keys: ['N'], label: 'shortcuts.newFolder' },
      { keys: ['?'], label: 'shortcuts.help' },
    ],
  },
  {
    title: 'shortcuts.navigation',
    items: [
      { keys: ['G', 'H'], label: 'shortcuts.goHome', seq: true },
      { keys: ['G', 'I'], label: 'shortcuts.goInbox', seq: true },
      { keys: ['G', 'D'], label: 'shortcuts.goDocuments', seq: true },
      { keys: ['G', 'F'], label: 'shortcuts.goFolders', seq: true },
      { keys: ['G', 'T'], label: 'shortcuts.goTags', seq: true },
      { keys: ['G', 'S'], label: 'shortcuts.goSettings', seq: true },
    ],
  },
  {
    title: 'shortcuts.documents',
    items: [
      { keys: [modKey(), 'A'], label: 'shortcuts.selectAll' },
      { keys: ['Esc'], label: 'shortcuts.clearSelection' },
      { keys: ['Delete'], label: 'shortcuts.deleteSelection' },
    ],
  },
  {
    title: 'inbox.title',
    items: [
      { keys: ['J'], label: 'shortcuts.inboxNext' },
      { keys: ['K'], label: 'shortcuts.inboxPrev' },
      { keys: ['E'], label: 'shortcuts.inboxDone' },
      { keys: ['T'], label: 'shortcuts.inboxTag' },
      { keys: ['F'], label: 'shortcuts.inboxFolder' },
    ],
  },
]
</script>

<template>
  <Dialog v-model:open="ui.shortcutsOpen" :title="t('shortcuts.title')" size="lg">
    <div class="grid gap-6 pb-2 sm:grid-cols-2">
      <section v-for="group in groups" :key="group.title">
        <h3 class="mb-2 text-xs font-medium text-muted-foreground">{{ t(group.title) }}</h3>
        <dl class="flex flex-col">
          <div
            v-for="item in group.items"
            :key="item.label"
            class="flex h-9 items-center justify-between gap-4 border-b border-border last:border-0"
          >
            <dt class="text-sm">{{ t(item.label) }}</dt>
            <dd class="flex items-center gap-1">
              <template v-for="(k, i) in item.keys" :key="k">
                <span v-if="i > 0 && item.seq" class="text-[11px] text-subtle-foreground">{{ t('shortcuts.then') }}</span>
                <Kbd>{{ k }}</Kbd>
              </template>
            </dd>
          </div>
        </dl>
      </section>
    </div>
  </Dialog>
</template>
