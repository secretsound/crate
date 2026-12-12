<script setup lang="ts">
import type { Component } from 'vue'
import type { RouteLocationRaw } from 'vue-router'
import { cn } from '@/lib/utils'
import Tip from '@/components/ui/Tip.vue'

defineOptions({ inheritAttrs: false })

withDefaults(
  defineProps<{
    to: RouteLocationRaw
    icon: Component
    label: string
    badge?: number
    collapsed?: boolean
    active?: boolean
    exact?: boolean
  }>(),
  // Absent boolean props cast to false; keep undefined so route matching applies.
  { active: undefined },
)
</script>

<template>
  <Tip :content="collapsed ? label : undefined" side="right">
    <RouterLink v-slot="{ href, navigate, isActive, isExactActive }" :to="to" custom>
      <a
        :href="href"
        :aria-current="(active ?? (exact ? isExactActive : isActive)) ? 'page' : undefined"
        :class="
          cn(
            'group relative flex h-8 items-center gap-2.5 rounded-md px-2 text-[13px] font-medium transition-colors',
            (active ?? (exact ? isExactActive : isActive))
              ? 'bg-primary-soft text-primary-text'
              : 'text-foreground/75 hover:bg-hover hover:text-foreground',
            collapsed && 'justify-center px-0',
          )
        "
        v-bind="$attrs"
        @click="navigate"
      >
        <component :is="icon" class="size-4 shrink-0" />
        <span v-if="!collapsed" class="flex-1 truncate">{{ label }}</span>
        <span
          v-if="badge && !collapsed"
          class="rounded-full bg-muted px-1.5 text-[11px] font-medium tabular text-muted-foreground"
          >{{ badge }}</span
        >
        <span v-else-if="badge && collapsed" class="absolute top-1 right-2 size-1.5 rounded-full bg-primary" />
      </a>
    </RouterLink>
  </Tip>
</template>
