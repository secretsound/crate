<script setup lang="ts">
import { DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuRoot, DropdownMenuSeparator, DropdownMenuTrigger } from 'reka-ui'
import { Bookmark, FolderTree, Keyboard, Layers, LogOut, MessageCircle, Monitor, Moon, Settings, Sun } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as api from '@/api'
import Avatar from '@/components/ui/Avatar.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/DropdownMenuItem.vue'
import { menuItemClass, menuLabelClass, menuSeparatorClass } from '@/components/ui/menu-styles'
import { useMe, useSavedViews, queryClient } from '@/queries'
import { usePreferences, type Theme } from '@/stores/preferences'
import { useUi } from '@/stores/ui'
import { cn } from '@/lib/utils'
import { useIsMobile } from '@/composables/useBreakpoints'
import { spaceLabel, useActiveSpace } from '@/composables/useActiveSpace'
import { useNavSections, type NavLink } from './nav'

const { t } = useI18n()
const me = useMe()
const prefs = usePreferences()
const ui = useUi()
const router = useRouter()
const isMobile = useIsMobile()
const nav = useNavSections()
const saved = useSavedViews()
const spaceState = useActiveSpace()
const ALL_SPACES = '__all__'
// Phones have no sidebar, so the account menu carries its sections; the
// bottom bar already covers Home, Inbox and Search.
const menuTop = computed<NavLink[]>(() =>
  isMobile.value
    ? [
        { id: 'ask', to: '/ask', icon: MessageCircle, label: t('nav.ask') },
      ]
    : [],
)
const menuSections = computed(() => {
  if (!isMobile.value) return []
  const smart: NavLink[] = (saved.data.value ?? [])
    .filter((v) => v.showInSidebar)
    .map((v) => ({ id: `view-${v.id}`, to: v.query.replace(/^\?/, '') ? `/documents?${v.query.replace(/^\?/, '')}` : '/documents', icon: Bookmark, label: v.name }))
  return nav.sections.value.map((section) =>
    section.id === 'library'
      ? {
          ...section,
          // All documents, then Folders and smart folders, then the rest.
          items: [
            ...section.items.slice(0, 1),
            { id: 'folders', to: '/folders', icon: FolderTree, label: t('nav.folders') },
            ...smart,
            ...section.items.slice(1),
          ],
        }
      : section,
  )
})

const themes: { value: Theme; icon: typeof Sun; label: string }[] = [
  { value: 'light', icon: Sun, label: 'topbar.themeLight' },
  { value: 'dark', icon: Moon, label: 'topbar.themeDark' },
  { value: 'system', icon: Monitor, label: 'topbar.themeSystem' },
]

async function signOut() {
  let endSession = ''
  try {
    const res = await api.auth.logout()
    endSession = res?.endSessionUrl ?? ''
  } finally {
    queryClient.clear()
    // Optional single sign-out at the identity provider (off unless an admin enabled it).
    if (/^https?:\/\//.test(endSession)) window.location.assign(endSession)
    else await router.replace({ name: 'login' })
  }
}
</script>

<template>
  <DropdownMenuRoot>
    <DropdownMenuTrigger
      class="inline-flex size-9 items-center justify-center rounded-full outline-none hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring"
      :aria-label="t('topbar.userMenu')"
    >
      <Avatar :name="me.data.value?.displayName || me.data.value?.username || '?'" />
    </DropdownMenuTrigger>
    <DropdownMenuContent
      align="end"
      class="w-60 max-h-[var(--reka-dropdown-menu-content-available-height)] overflow-y-auto scrollbar-thin"
    >
      <div class="px-2 py-2">
        <div class="truncate text-sm font-medium">{{ me.data.value?.displayName || me.data.value?.username }}</div>
        <div class="truncate text-xs text-muted-foreground">{{ me.data.value?.email || me.data.value?.username }}</div>
      </div>
      <template v-if="isMobile && spaceState.worthShowing.value">
        <DropdownMenuSeparator :class="menuSeparatorClass" />
        <div :class="menuLabelClass">{{ t('access.spaces.title') }}</div>
        <DropdownMenuRadioGroup
          :model-value="spaceState.activeId.value ?? ALL_SPACES"
          @update:model-value="spaceState.select($event === ALL_SPACES ? null : String($event))"
        >
          <DropdownMenuRadioItem :value="ALL_SPACES" :class="cn(menuItemClass, 'data-[state=checked]:text-primary-text')">
            <Layers /> {{ t('access.spaces.all') }}
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem
            v-for="s in spaceState.list.value"
            :key="s.id"
            :value="s.id"
            :class="cn(menuItemClass, 'data-[state=checked]:text-primary-text')"
          >
            {{ spaceLabel(s, t) }}
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </template>
      <DropdownMenuSeparator :class="menuSeparatorClass" />
      <div :class="menuLabelClass">{{ t('topbar.theme') }}</div>
      <DropdownMenuRadioGroup v-model="prefs.theme">
        <DropdownMenuRadioItem
          v-for="opt in themes"
          :key="opt.value"
          :value="opt.value"
          :class="cn(menuItemClass, 'data-[state=checked]:text-primary-text data-[state=checked]:[&_svg]:text-primary-text')"
        >
          <component :is="opt.icon" />
          {{ t(opt.label) }}
        </DropdownMenuRadioItem>
      </DropdownMenuRadioGroup>
      <DropdownMenuSeparator :class="menuSeparatorClass" />
      <DropdownMenuItem shortcut="?" @select="ui.shortcutsOpen = true">
        <Keyboard /> {{ t('topbar.shortcuts') }}
      </DropdownMenuItem>
      <template v-if="menuTop.length">
        <DropdownMenuSeparator :class="menuSeparatorClass" />
        <DropdownMenuItem v-for="item in menuTop" :key="item.id" @select="router.push(item.to)">
          <component :is="item.icon" /> {{ item.label }}
        </DropdownMenuItem>
      </template>
      <template v-for="section in menuSections" :key="section.id">
        <DropdownMenuSeparator :class="menuSeparatorClass" />
        <div :class="menuLabelClass">{{ section.label }}</div>
        <DropdownMenuItem v-for="item in section.items" :key="item.id" @select="router.push(item.to)">
          <component :is="item.icon" /> {{ item.label }}
        </DropdownMenuItem>
      </template>
      <DropdownMenuSeparator :class="menuSeparatorClass" />
      <DropdownMenuItem @select="router.push('/settings')"> <Settings /> {{ t('nav.settings') }} </DropdownMenuItem>
      <DropdownMenuItem @select="signOut"> <LogOut /> {{ t('topbar.signOut') }} </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenuRoot>
</template>
