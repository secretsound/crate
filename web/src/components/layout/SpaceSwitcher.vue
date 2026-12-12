<script setup lang="ts">
import { DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuRoot, DropdownMenuSeparator, DropdownMenuTrigger } from 'reka-ui'
import { ChevronsUpDown, Home, Layers, Lock, Users } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import { menuItemClass, menuSeparatorClass } from '@/components/ui/menu-styles'
import { cn } from '@/lib/utils'
import { spaceLabel, useActiveSpace } from '@/composables/useActiveSpace'

defineProps<{ collapsed?: boolean }>()
const { t } = useI18n()
const { list, activeId, active, label, worthShowing, select } = useActiveSpace()
const ALL = '__all__'

function iconFor(kind?: string) {
  return kind === 'personal' ? Lock : kind === 'household' ? Home : kind ? Users : Layers
}
</script>

<template>
  <DropdownMenuRoot v-if="worthShowing">
    <DropdownMenuTrigger
      :class="
        cn(
          'flex h-8 items-center gap-2 rounded-md border border-border bg-background text-[13px] font-medium outline-none hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring',
          collapsed ? 'w-full justify-center px-0' : 'w-full px-2',
        )
      "
      :aria-label="t('access.spaces.switch')"
      data-testid="space-switcher"
    >
      <span class="size-2 shrink-0 rounded-full bg-primary" :style="active?.color ? { backgroundColor: active.color } : undefined" />
      <template v-if="!collapsed">
        <span class="min-w-0 flex-1 truncate text-left">{{ label }}</span>
        <ChevronsUpDown class="size-3.5 shrink-0 text-muted-foreground" />
      </template>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="start" class="w-56">
      <DropdownMenuRadioGroup :model-value="activeId ?? ALL" @update:model-value="select($event === ALL ? null : String($event))">
        <DropdownMenuRadioItem :value="ALL" :class="cn(menuItemClass, 'data-[state=checked]:text-primary-text')">
          <Layers /> {{ t('access.spaces.all') }}
        </DropdownMenuRadioItem>
        <DropdownMenuSeparator :class="menuSeparatorClass" />
        <DropdownMenuRadioItem
          v-for="s in list"
          :key="s.id"
          :value="s.id"
          :data-testid="`space-option-${s.kind}`"
          :class="cn(menuItemClass, 'data-[state=checked]:text-primary-text')"
        >
          <component :is="iconFor(s.kind)" /> <span class="min-w-0 flex-1 truncate">{{ spaceLabel(s, t) }}</span>
        </DropdownMenuRadioItem>
      </DropdownMenuRadioGroup>
    </DropdownMenuContent>
  </DropdownMenuRoot>
</template>
