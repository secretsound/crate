<script setup lang="ts">
import { ChevronRight, Folder, FolderOpen } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import type { FolderNode } from '@/lib/folder-tree'
import { cn } from '@/lib/utils'
import { startFolderDrag } from '@/lib/dnd'
import { usePreferences } from '@/stores/preferences'
import { useFolderDropTarget } from '@/composables/useDropTarget'

const props = defineProps<{ node: FolderNode }>()
const prefs = usePreferences()
const route = useRoute()
const { t } = useI18n()

const expanded = computed(() => prefs.isExpanded(props.node.id))
const active = computed(() => route.name === 'folders' && route.params.folderId === props.node.id)
const hasChildren = computed(() => props.node.children.length > 0)
const { over, handlers } = useFolderDropTarget(() => props.node.id)

function toggle() {
  prefs.setExpanded(props.node.id, !expanded.value)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'ArrowRight' && hasChildren.value && !expanded.value) {
    e.preventDefault()
    prefs.setExpanded(props.node.id, true)
  } else if (e.key === 'ArrowLeft' && expanded.value) {
    e.preventDefault()
    prefs.setExpanded(props.node.id, false)
  }
}
</script>

<template>
  <li role="treeitem" :aria-expanded="hasChildren ? expanded : undefined" :aria-selected="active">
    <div
      :class="
        cn(
          'group relative flex h-8 items-center rounded-md pr-1.5 text-[13px] transition-colors',
          active ? 'bg-primary-soft text-primary-text font-medium' : 'text-foreground/80 hover:bg-hover hover:text-foreground',
          over && 'bg-primary-soft ring-2 ring-ring ring-inset',
        )
      "
      :style="{ paddingLeft: `${node.depth * 12 + 4}px` }"
      v-on="handlers"
    >
      <button
        v-if="hasChildren"
        type="button"
        class="inline-flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground hover:text-foreground"
        :aria-label="expanded ? t('nav.collapseFolder', { name: node.name }) : t('nav.expandFolder', { name: node.name })"
        tabindex="-1"
        @click.stop="toggle"
      >
        <ChevronRight class="size-3.5 transition-transform duration-150" :class="expanded && 'rotate-90'" />
      </button>
      <span v-else class="size-5 shrink-0" />
      <RouterLink
        :to="{ name: 'folders', params: { folderId: node.id } }"
        class="flex min-w-0 flex-1 items-center gap-2 self-stretch rounded px-1 outline-none focus-visible:ring-2 focus-visible:ring-ring"
        draggable="true"
        @dragstart="startFolderDrag($event, node.id, node.name)"
        @keydown="onKeydown"
      >
        <component
          :is="active || over ? FolderOpen : Folder"
          class="size-4 shrink-0"
          :class="active ? 'text-primary-text' : 'text-muted-foreground'"
        />
        <span class="truncate">{{ node.name }}</span>
      </RouterLink>
      <span v-if="node.documentCount" class="ml-1 text-[11px] tabular text-subtle-foreground">{{ node.documentCount }}</span>
    </div>
    <ul v-if="hasChildren && expanded" role="group">
      <FolderTreeItem v-for="child in node.children" :key="child.id" :node="child" />
    </ul>
  </li>
</template>
