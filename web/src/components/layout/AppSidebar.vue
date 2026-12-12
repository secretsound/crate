<script setup lang="ts">
import {
  ChevronRight,
  FolderTree,
  Home,
  Inbox,
  MessageCircle,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Search,
  Settings,
} from '@lucide/vue'
import { useLocalStorage } from '@vueuse/core'
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import Logo from '@/components/brand/Logo.vue'
import LogoMark from '@/components/brand/LogoMark.vue'
import Tip from '@/components/ui/Tip.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import NavItem from './NavItem.vue'
import SpaceSwitcher from './SpaceSwitcher.vue'
import FolderTreeItem from './FolderTreeItem.vue'
import { useFolders, useSavedViews, useStats } from '@/queries'
import { buildFolderTree, folderAncestors } from '@/lib/folder-tree'
import { cn } from '@/lib/utils'
import { usePreferences } from '@/stores/preferences'
import { useUi } from '@/stores/ui'
import { useFolderDropTarget } from '@/composables/useDropTarget'
import SmartFolderItem from './SmartFolderItem.vue'
import { savedViewMatches, useNavSections, type NavSection } from './nav'

const { t } = useI18n()
const prefs = usePreferences()
const ui = useUi()
const route = useRoute()
const folders = useFolders()
const stats = useStats()
const saved = useSavedViews()
const smart = computed(() => (saved.data.value ?? []).filter((v) => v.showInSidebar))
const smartActive = computed(() => smart.value.some((v) => savedViewMatches(v.query, route.path, route.query)))
const nav = useNavSections()

const collapsed = computed(() => prefs.sidebarCollapsed)
const tree = computed(() => buildFolderTree(folders.data.value ?? []))
const foldersRootActive = computed(() => route.name === 'folders' && !route.params.folderId)
const inboxDrop = useFolderDropTarget(() => null)

const closedSections = useLocalStorage<Record<string, boolean>>('crate:sidebar-closed-sections', {})
const isOpen = (id: NavSection['id']) => collapsed.value || !closedSections.value[id]
function toggleSection(id: NavSection['id']) {
  closedSections.value = { ...closedSections.value, [id]: !closedSections.value[id] }
}

// Reveal the current folder in the tree.
watch(
  () => [route.params.folderId, folders.data.value] as const,
  ([id, list]) => {
    if (typeof id !== 'string' || !list) return
    for (const f of folderAncestors(list, id).slice(0, -1)) {
      if (!prefs.isExpanded(f.id)) prefs.setExpanded(f.id, true)
    }
  },
  { immediate: true },
)
</script>

<template>
  <aside
    :class="
      cn(
        'flex h-full shrink-0 flex-col border-r border-border bg-surface transition-[width] duration-200 ease-out',
        collapsed ? 'w-[var(--sidebar-collapsed-width)]' : 'w-[var(--sidebar-width)]',
      )
    "
    :aria-label="t('nav.mainNavigation')"
  >
    <div :class="cn('flex h-[var(--topbar-height)] shrink-0 items-center px-3', collapsed ? 'justify-center' : 'justify-between')">
      <RouterLink to="/" class="rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring" aria-label="Crate">
        <LogoMark v-if="collapsed" class="size-7" />
        <Logo v-else size="sm" />
      </RouterLink>
      <Tip v-if="!collapsed" :content="t('nav.collapseSidebar')" side="right" shortcut="[">
        <button
          type="button"
          class="inline-flex size-7 items-center justify-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
          :aria-label="t('nav.collapseSidebar')"
          @click="prefs.sidebarCollapsed = true"
        >
          <PanelLeftClose class="size-4" />
        </button>
      </Tip>
    </div>

    <div class="shrink-0 px-2 pb-2"><SpaceSwitcher :collapsed="collapsed" /></div>

    <nav class="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-2 pb-3 scrollbar-thin">
      <div class="flex flex-col gap-0.5">
        <NavItem to="/" exact :icon="Home" :label="t('nav.home')" :collapsed="collapsed" />
        <div
          :class="cn('rounded-md', inboxDrop.over.value && 'ring-2 ring-ring')"
          v-on="inboxDrop.handlers"
        >
          <NavItem to="/inbox" :icon="Inbox" :label="t('nav.inbox')" :badge="stats.data.value?.needsReview ?? stats.data.value?.inbox" :collapsed="collapsed" />
        </div>
        <NavItem to="/search" :icon="Search" :label="t('nav.search')" :collapsed="collapsed" />
        <NavItem to="/ask" :icon="MessageCircle" :label="t('nav.ask')" :collapsed="collapsed" />
      </div>

      <section
        v-for="section in nav.sections.value"
        :key="section.id"
        class="flex flex-col gap-0.5"
        :aria-labelledby="collapsed ? undefined : `sidebar-${section.id}`"
        :data-testid="`sidebar-section-${section.id}`"
      >
        <div v-if="collapsed" class="mx-2 mb-1 h-px bg-border" aria-hidden="true" />
        <h2 v-else :id="`sidebar-${section.id}`" class="flex h-7 items-center">
          <button
            type="button"
            class="group flex h-7 flex-1 items-center gap-1 rounded-md px-2 text-left text-xs font-medium text-muted-foreground outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
            :aria-expanded="isOpen(section.id)"
            :aria-controls="`sidebar-${section.id}-items`"
            :title="t('nav.toggleSection', { name: section.label })"
            @click="toggleSection(section.id)"
          >
            <span class="flex-1">{{ section.label }}</span>
            <ChevronRight
              :class="cn('size-3.5 opacity-0 transition-[transform,opacity] group-hover:opacity-100 group-focus-visible:opacity-100', isOpen(section.id) && 'rotate-90')"
            />
          </button>
        </h2>

        <div v-show="isOpen(section.id)" :id="`sidebar-${section.id}-items`" class="flex flex-col gap-0.5">
          <template v-if="section.id === 'library'">
            <NavItem
              v-for="item in section.items.slice(0, 1)"
              :key="item.id"
              :to="item.to"
              :icon="item.icon"
              :label="item.label"
              :collapsed="collapsed"
              :active="item.active && !smartActive"
            />
            <NavItem
              v-if="collapsed"
              :to="{ name: 'folders' }"
              :icon="FolderTree"
              :label="t('nav.folders')"
              collapsed
              :active="route.name === 'folders'"
            />
            <div v-else class="mb-1">
              <div class="group flex h-7 items-center justify-between pr-0 pl-2">
                <RouterLink
                  :to="{ name: 'folders' }"
                  :class="
                    cn(
                      'text-[13px] font-medium hover:text-foreground',
                      foldersRootActive ? 'text-primary-text' : 'text-foreground/75',
                    )
                  "
                  >{{ t('nav.folders') }}</RouterLink
                >
                <Tip :content="t('nav.newFolder')">
                  <button
                    type="button"
                    class="inline-flex size-6 items-center justify-center rounded text-muted-foreground opacity-70 hover:bg-hover hover:text-foreground group-hover:opacity-100 focus-visible:opacity-100"
                    :aria-label="t('nav.newFolder')"
                    @click="ui.requestNewFolder(null)"
                  >
                    <Plus class="size-3.5" />
                  </button>
                </Tip>
              </div>
              <div v-if="folders.isPending.value" class="space-y-1.5 px-2 py-1">
                <Skeleton v-for="i in 4" :key="i" class="h-5" :style="{ width: `${90 - i * 12}%` }" />
              </div>
              <ul v-else-if="tree.length" role="tree" :aria-label="t('nav.folders')" class="flex flex-col gap-px">
                <FolderTreeItem v-for="node in tree" :key="node.id" :node="node" />
              </ul>
              <button
                v-else
                type="button"
                class="flex h-8 w-full items-center gap-2 rounded-md px-2 text-[13px] text-muted-foreground hover:bg-hover hover:text-foreground"
                @click="ui.requestNewFolder(null)"
              >
                <Plus class="size-4" /> {{ t('nav.newFolder') }}
              </button>
            </div>

            <div v-if="smart.length" class="mb-1 flex flex-col gap-0.5">
              <h3 v-if="!collapsed" class="flex h-7 items-center px-2 text-[13px] font-medium text-foreground/75">{{ t('nav.smartFolders') }}</h3>
              <SmartFolderItem v-for="view in smart" :key="view.id" :view="view" :collapsed="collapsed" />
            </div>
          </template>

          <NavItem
            v-for="item in section.id === 'library' ? section.items.slice(1) : section.items"
            :key="item.id"
            :to="item.to"
            :icon="item.icon"
            :label="item.label"
            :active="item.active"
            :collapsed="collapsed"
          />
        </div>
      </section>
    </nav>

    <div class="flex flex-col gap-0.5 border-t border-border p-2">
      <NavItem to="/settings" :icon="Settings" :label="t('nav.settings')" :collapsed="collapsed" />
      <Tip v-if="collapsed" :content="t('nav.expandSidebar')" side="right" shortcut="[">
        <button
          type="button"
          class="mt-1 inline-flex h-8 items-center justify-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
          :aria-label="t('nav.expandSidebar')"
          @click="prefs.sidebarCollapsed = false"
        >
          <PanelLeftOpen class="size-4" />
        </button>
      </Tip>
    </div>
  </aside>
</template>
