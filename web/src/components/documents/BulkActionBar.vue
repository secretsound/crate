<script setup lang="ts">
import { DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { Boxes, FolderInput, MoreHorizontal, Tag, Trash2, X } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ID } from '@/api'
import Button from '@/components/ui/Button.vue'
import Tip from '@/components/ui/Tip.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import ActionMenuItems from '@/components/ui/ActionMenuItems.vue'
import { useDocumentMenu } from '@/composables/useDocumentMenu'
import { useBulk } from '@/stores/bulk'
import EntityPicker from '@/components/common/EntityPicker.vue'
import { addEntities, removeEntities, trashDocuments } from '@/composables/useDocumentActions'
import { useIsMobile } from '@/composables/useBreakpoints'

const props = defineProps<{ ids: ID[] }>()
const emit = defineEmits<{ clear: [] }>()
const { t } = useI18n()
const bulk = useBulk()
const isMobile = useIsMobile()
const { actionsFor } = useDocumentMenu()

const more = computed(() =>
  actionsFor(props.ids, { onDone: () => emit('clear'), includeOpen: false }).filter(
    (a) => !['move', 'tags', 'delete'].includes(a.id),
  ),
)

// Entities picked in this session: checking adds to every selected document, unchecking removes.
const picked = ref<ID[]>([])
watch(
  () => props.ids.join(),
  () => (picked.value = []),
)
function onEntities(next: ID[]) {
  const added = next.filter((id) => !picked.value.includes(id))
  const removed = picked.value.filter((id) => !next.includes(id))
  picked.value = next
  if (added.length) void addEntities(props.ids, added)
  if (removed.length) void removeEntities(props.ids, removed)
}

function trash() {
  void trashDocuments(props.ids)
  emit('clear')
}
</script>

<template>
  <Transition
    enter-active-class="transition duration-200 ease-out"
    leave-active-class="transition duration-150 ease-out"
    enter-from-class="opacity-0 translate-y-3"
    leave-to-class="opacity-0 translate-y-3"
  >
    <div
      v-if="ids.length"
      role="toolbar"
      :aria-label="t('browse.selected', { count: ids.length })"
      class="fixed left-1/2 z-40 flex -translate-x-1/2 items-center gap-1 rounded-xl border border-border bg-popover p-1.5 shadow-lg"
      :class="isMobile ? 'bottom-[calc(var(--mobile-nav-height)+env(safe-area-inset-bottom)+0.75rem)]' : 'bottom-6'"
    >
      <Tip :content="t('actions.clearSelection')" shortcut="Esc">
        <Button variant="ghost" size="icon-sm" :aria-label="t('actions.clearSelection')" @click="emit('clear')">
          <X />
        </Button>
      </Tip>
      <span class="px-1.5 text-[13px] font-medium whitespace-nowrap tabular">{{ t('browse.selected', { count: ids.length }) }}</span>
      <div class="mx-1 h-5 w-px bg-border" />
      <Button variant="ghost" size="sm" @click="bulk.open('move', ids, () => emit('clear'))">
        <FolderInput /> <span class="max-sm:sr-only">{{ t('actions.moveTo') }}</span>
      </Button>
      <Button variant="ghost" size="sm" @click="bulk.open('addTags', ids)">
        <Tag /> <span class="max-sm:sr-only">{{ t('actions.addTags') }}</span>
      </Button>
      <EntityPicker
        :model-value="picked"
        :label="t('actions.addEntities')"
        hide-chevron
        trigger-class="h-8 min-h-8 w-auto px-3 font-medium"
        @change="onEntities"
      >
        <Boxes class="size-4" /> <span class="max-sm:sr-only">{{ t('actions.addEntities') }}</span>
      </EntityPicker>
      <DropdownMenuRoot>
        <DropdownMenuTrigger as-child>
          <Button variant="ghost" size="icon-sm" :aria-label="t('common.moreActions')"><MoreHorizontal /></Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent side="top" align="end">
          <ActionMenuItems :items="more" kind="dropdown" />
        </DropdownMenuContent>
      </DropdownMenuRoot>
      <Tip :content="t('actions.delete')" shortcut="Del">
        <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('actions.delete')" @click="trash">
          <Trash2 />
        </Button>
      </Tip>
    </div>
  </Transition>
</template>
