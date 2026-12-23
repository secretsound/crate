<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import AppSidebar from './AppSidebar.vue'
import TopBar from './TopBar.vue'
import UploadQueueBanner from './UploadQueueBanner.vue'
import MobileNav from './MobileNav.vue'
import DropOverlay from './DropOverlay.vue'
import CommandPalette from './CommandPalette.vue'
import ShortcutsDialog from './ShortcutsDialog.vue'
import NewFolderDialog from './NewFolderDialog.vue'
import ScanSheet from './ScanSheet.vue'
import ReauthDialog from '@/components/common/ReauthDialog.vue'
import ShareDialog from '@/components/access/ShareDialog.vue'
import ClassifyDialog from '@/components/access/ClassifyDialog.vue'
import BulkDialogs from '@/components/documents/BulkDialogs.vue'
import ScanDialog from '@/components/capture/ScanDialog.vue'
import PlaceDialog from '@/components/capture/PlaceDialog.vue'
import { useIsMobile } from '@/composables/useBreakpoints'
import { useLiveEvents } from '@/composables/useLiveEvents'
import { useGlobalShortcuts } from '@/composables/useGlobalShortcuts'
import { useUi } from '@/stores/ui'
import { useUploads } from '@/stores/uploads'

const { t } = useI18n()
const isMobile = useIsMobile()
const ui = useUi()
const uploads = useUploads()
const route = useRoute()

const filePicker = ref<HTMLInputElement>()
const camera = ref<HTMLInputElement>()

useLiveEvents()
useGlobalShortcuts()

watch(
  () => ui.filePickerRequest,
  () => filePicker.value?.click(),
)
watch(
  () => ui.cameraRequest,
  () => camera.value?.click(),
)

// Pages that know about a folder set this; everything else resets it.
watch(
  () => route.fullPath,
  () => {
    if (route.name !== 'folders') ui.currentFolderId = null
  },
)

function onFiles(e: Event) {
  const input = e.target as HTMLInputElement
  const files = [...(input.files ?? [])]
  input.value = ''
  if (files.length) void uploads.upload(files, ui.currentFolderId)
}
</script>

<template>
  <div class="flex h-dvh overflow-hidden bg-background">
    <a
      href="#main"
      class="sr-only z-[100] rounded-md bg-primary px-3 py-2 text-sm font-medium text-primary-foreground focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
      >{{ t('nav.skipToContent') }}</a
    >
    <AppSidebar v-if="!isMobile" />
    <div class="flex min-w-0 flex-1 flex-col">
      <TopBar />
      <UploadQueueBanner />
      <main
        id="main"
        tabindex="-1"
        class="relative min-h-0 flex-1 overflow-y-auto outline-none scrollbar-thin"
        :class="isMobile && 'pb-[calc(var(--mobile-nav-height)+env(safe-area-inset-bottom))]'"
      >
        <RouterView v-slot="{ Component, route: r }">
          <component :is="Component" :key="r.name === 'document' ? r.fullPath : String(r.name)" />
        </RouterView>
      </main>
    </div>
    <MobileNav v-if="isMobile" />

    <DropOverlay />
    <CommandPalette />
    <ShortcutsDialog />
    <NewFolderDialog />
    <ScanSheet />
    <BulkDialogs />
    <ScanDialog v-model:open="ui.networkScanOpen" />
    <PlaceDialog />
    <ReauthDialog />
    <ShareDialog />
    <ClassifyDialog />

    <input
      ref="filePicker"
      type="file"
      multiple
      class="hidden"
      accept="application/pdf,image/*,.pdf,.png,.jpg,.jpeg,.heic,.tif,.tiff,.txt,.doc,.docx,.odt,.eml,.m4a,.mp3,.wav,.ogg,.oga,audio/*"
      @change="onFiles"
    />
    <input ref="camera" type="file" accept="image/*" capture="environment" class="hidden" @change="onFiles" />
  </div>
</template>
