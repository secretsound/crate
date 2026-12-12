<script setup lang="ts">
import { ContextMenuRoot, ContextMenuTrigger } from 'reka-ui'
import ContextMenuContent from '@/components/ui/ContextMenuContent.vue'
import ActionMenuItems from '@/components/ui/ActionMenuItems.vue'
import type { MenuAction } from '@/components/ui/actions'

defineProps<{ items: MenuAction[] }>()
const emit = defineEmits<{ openChange: [open: boolean] }>()
</script>

<template>
  <ContextMenuRoot @update:open="emit('openChange', $event)">
    <ContextMenuTrigger as-child><slot /></ContextMenuTrigger>
    <ContextMenuContent v-if="items.length">
      <ActionMenuItems :items="items" kind="context" />
    </ContextMenuContent>
  </ContextMenuRoot>
</template>
