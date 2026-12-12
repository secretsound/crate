<script setup lang="ts">
import { FolderTree, Home, Inbox, Plus, Search } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { computed } from 'vue'
import { useStats } from '@/queries'
import { useUi } from '@/stores/ui'
import { cn } from '@/lib/utils'

const { t } = useI18n()
const ui = useUi()
const route = useRoute()
const stats = useStats()

const items = computed(() => [
  { to: '/', icon: Home, label: t('nav.home'), active: route.name === 'home' },
  {
    to: '/folders',
    icon: FolderTree,
    label: t('nav.browse'),
    active: ['folders', 'documents', 'document', 'tags', 'correspondents', 'kinds', 'trash'].includes(String(route.name)),
  },
  { to: '/search', icon: Search, label: t('nav.search'), active: route.name === 'search' },
  { to: '/inbox', icon: Inbox, label: t('nav.inbox'), active: route.name === 'inbox', badge: stats.data.value?.inbox },
])
</script>

<template>
  <nav
    class="fixed inset-x-0 bottom-0 z-40 border-t border-border bg-background/90 pb-safe backdrop-blur-md"
    :aria-label="t('nav.mainNavigation')"
  >
    <div class="mx-auto grid h-[var(--mobile-nav-height)] max-w-lg grid-cols-5 items-center px-1">
      <template v-for="(item, i) in items" :key="item.to">
        <button
          v-if="i === 2"
          type="button"
          class="mx-auto -mt-5 flex size-14 items-center justify-center rounded-2xl bg-primary text-primary-foreground shadow-lg outline-none ring-4 ring-background transition-transform active:scale-95 focus-visible:ring-ring"
          :aria-label="t('nav.scan')"
          @click="ui.scanSheetOpen = true"
        >
          <Plus class="size-6" stroke-width="2.25" />
        </button>
        <RouterLink
          :to="item.to"
          :aria-current="item.active ? 'page' : undefined"
          :class="
            cn(
              'relative flex h-full min-h-11 flex-col items-center justify-center gap-0.5 rounded-lg text-[11px] font-medium transition-colors',
              item.active ? 'text-primary-text' : 'text-muted-foreground',
            )
          "
        >
          <component :is="item.icon" class="size-[22px]" :stroke-width="item.active ? 2.25 : 1.75" />
          <span>{{ item.label }}</span>
          <span
            v-if="item.badge"
            class="absolute top-1.5 left-1/2 ml-1.5 min-w-4 rounded-full bg-primary px-1 text-center text-[10px] leading-4 font-semibold text-primary-foreground"
            >{{ item.badge > 99 ? '99+' : item.badge }}</span
          >
        </RouterLink>
      </template>
    </div>
  </nav>
</template>
