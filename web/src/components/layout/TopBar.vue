<script setup lang="ts">
import { ScanLine, Search, Upload } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import Button from '@/components/ui/Button.vue'
import Kbd from '@/components/ui/Kbd.vue'
import Tip from '@/components/ui/Tip.vue'
import Logo from '@/components/brand/Logo.vue'
import NotificationBell from '@/components/automations/NotificationBell.vue'
import ProcessingTray from './ProcessingTray.vue'
import UserMenu from './UserMenu.vue'
import { useUi } from '@/stores/ui'
import { useIsMobile } from '@/composables/useBreakpoints'
import { modKey } from '@/lib/utils'
import { useScanners } from '@/queries/capture'

const { t } = useI18n()
const ui = useUi()
const route = useRoute()
const router = useRouter()
const isMobile = useIsMobile()
const scanners = useScanners()
const canScan = computed(() => (scanners.data.value ?? []).some((s) => s.profiles.length > 0))

const q = ref('')
const input = ref<HTMLInputElement>()

watch(
  () => ui.searchFocusRequest,
  () => {
    if (route.name === 'search') return
    input.value?.focus()
  },
)

function submit() {
  const query = q.value.trim()
  void router.push({ name: 'search', query: query ? { q: query } : {} })
  q.value = ''
  input.value?.blur()
}
</script>

<template>
  <header
    class="sticky top-0 z-30 flex h-[var(--topbar-height)] shrink-0 items-center gap-2 border-b border-border bg-background/85 px-3 backdrop-blur-md pt-safe md:px-4"
  >
    <RouterLink v-if="isMobile" to="/" class="rounded-md" aria-label="Crate"><Logo size="sm" /></RouterLink>

    <form
      v-if="!isMobile && route.name !== 'search'"
      role="search"
      class="relative w-full max-w-md"
      @submit.prevent="submit"
    >
      <Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
      <input
        ref="input"
        v-model="q"
        type="search"
        :placeholder="t('topbar.searchPlaceholder')"
        :aria-label="t('search.label')"
        class="h-9 w-full rounded-lg border border-transparent bg-muted pr-20 pl-9 text-sm outline-none transition-[background-color,border-color,box-shadow] placeholder:text-subtle-foreground hover:bg-hover focus:border-ring focus:bg-background focus:ring-3 focus:ring-ring/20"
        @keydown.esc="input?.blur()"
      />
      <button
        type="button"
        class="absolute top-1/2 right-2 flex -translate-y-1/2 items-center gap-1 rounded"
        :aria-label="t('topbar.commandPalette')"
        @click="ui.paletteOpen = true"
      >
        <Kbd>{{ modKey() }}</Kbd><Kbd>K</Kbd>
      </button>
    </form>

    <div class="ml-auto flex items-center gap-1">
      <Tip v-if="isMobile" :content="t('nav.search')">
        <Button variant="ghost" size="icon" :aria-label="t('nav.search')" @click="router.push('/search')">
          <Search class="size-[18px]" />
        </Button>
      </Tip>
      <Tip v-if="!isMobile && canScan" :content="t('capture.scan.menu')">
        <Button variant="outline" size="sm" data-testid="topbar-scan" @click="ui.networkScanOpen = true">
          <ScanLine />
          {{ t('capture.scan.menuShort') }}
        </Button>
      </Tip>
      <Tip v-if="!isMobile" :content="t('actions.upload')" shortcut="U">
        <Button size="sm" class="mr-1" @click="ui.openFilePicker()">
          <Upload />
          {{ t('topbar.upload') }}
        </Button>
      </Tip>
      <NotificationBell />
      <ProcessingTray />
      <UserMenu />
    </div>
  </header>
</template>
