<script setup lang="ts">
import { Inbox, LayoutGrid, List } from '@lucide/vue'
import { ref } from 'vue'
import Badge from './Badge.vue'
import Button from './Button.vue'
import Checkbox from './Checkbox.vue'
import EmptyState from './EmptyState.vue'
import Input from './Input.vue'
import Kbd from './Kbd.vue'
import Progress from './Progress.vue'
import SegmentedControl from './SegmentedControl.vue'
import Skeleton from './Skeleton.vue'
import Switch from './Switch.vue'
import type { SegmentOption } from './actions'

const text = ref('')
const checked = ref(true)
const on = ref(false)
const layout = ref<'grid' | 'list'>('grid')
const layoutOptions: SegmentOption<'grid' | 'list'>[] = [
  { value: 'grid', label: 'Grid', icon: LayoutGrid },
  { value: 'list', label: 'List', icon: List },
]
</script>

<template>
  <Story title="Primitives" group="ui">
    <Variant title="Badges">
      <div class="flex flex-wrap gap-2">
        <Badge>Neutral</Badge>
        <Badge variant="outline">Outline</Badge>
        <Badge variant="accent">Accent</Badge>
        <Badge variant="success">Ready</Badge>
        <Badge variant="warning">Pending</Badge>
        <Badge variant="destructive">Failed</Badge>
      </div>
    </Variant>
    <Variant title="Form controls">
      <div class="flex max-w-sm flex-col gap-4">
        <Input v-model="text" placeholder="Search documents…" />
        <Input model-value="not-an-email" invalid />
        <label class="flex items-center gap-2 text-sm"><Checkbox v-model="checked" /> Include subfolders</label>
        <label class="flex items-center gap-2 text-sm"><Switch v-model="on" /> Compact mode</label>
        <SegmentedControl v-model="layout" :options="layoutOptions" label="Layout" icon-only size="sm" />
      </div>
    </Variant>
    <Variant title="Feedback">
      <div class="flex max-w-sm flex-col gap-4">
        <Progress :value="64" />
        <Progress :value="null" />
        <Skeleton class="h-4 w-48" />
        <Skeleton class="h-24 w-full rounded-lg" />
        <p class="text-sm text-muted-foreground">Press <Kbd>Ctrl</Kbd> <Kbd>K</Kbd> to search.</p>
      </div>
    </Variant>
    <Variant title="Empty state">
      <EmptyState :icon="Inbox" title="Your inbox is clear" description="New uploads land here until you file them.">
        <Button>Upload documents</Button>
      </EmptyState>
    </Variant>
  </Story>
</template>
