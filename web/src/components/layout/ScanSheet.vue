<script setup lang="ts">
import { Camera, FolderPlus, ScanLine, Upload } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Dialog from '@/components/ui/Dialog.vue'
import { useUi } from '@/stores/ui'
import { useScanners } from '@/queries/capture'

const { t } = useI18n()
const ui = useUi()
const scanners = useScanners(() => ui.scanSheetOpen)
const canScan = computed(() => (scanners.data.value ?? []).some((s) => s.profiles.length > 0))

function pick(action: 'camera' | 'files' | 'folder' | 'network') {
  ui.scanSheetOpen = false
  if (action === 'network') ui.networkScanOpen = true
  else if (action === 'camera') ui.openCamera()
  else if (action === 'files') ui.openFilePicker()
  else ui.requestNewFolder()
}

const options = computed(() => [
  { id: 'camera' as const, icon: Camera, label: 'actions.takePhoto', primary: true },
  ...(canScan.value ? [{ id: 'network' as const, icon: ScanLine, label: 'capture.scan.menu', primary: false }] : []),
  { id: 'files' as const, icon: Upload, label: 'actions.chooseFiles', primary: false },
  { id: 'folder' as const, icon: FolderPlus, label: 'actions.newFolder', primary: false },
])
</script>

<template>
  <Dialog v-model:open="ui.scanSheetOpen" :title="t('upload.scanTitle')" :description="t('upload.scanBody')" size="sm">
    <div class="flex flex-col gap-2 pb-2">
      <button
        v-for="opt in options"
        :key="opt.id"
        type="button"
        class="flex h-14 items-center gap-3 rounded-xl border px-4 text-left text-[15px] font-medium transition-colors"
        :class="
          opt.primary
            ? 'border-transparent bg-primary text-primary-foreground hover:bg-primary-hover'
            : 'border-border bg-background hover:bg-hover'
        "
        @click="pick(opt.id)"
      >
        <component :is="opt.icon" class="size-5" />
        {{ t(opt.label) }}
      </button>
    </div>
  </Dialog>
</template>
