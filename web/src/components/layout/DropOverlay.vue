<script setup lang="ts">
import { UploadCloud } from '@lucide/vue'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useFolders } from '@/queries'
import { useUi } from '@/stores/ui'
import { useUploads } from '@/stores/uploads'

/**
 * Drop-anywhere upload. The overlay is purely visual (pointer-events: none) so
 * folder tiles underneath can still catch drops for a specific folder.
 */
const { t } = useI18n()
const ui = useUi()
const uploads = useUploads()
const folders = useFolders()
const visible = ref(false)
let depth = 0

const target = computed(() => folders.data.value?.find((f) => f.id === ui.currentFolderId)?.name)

const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files')

function onEnter(e: DragEvent) {
  if (!hasFiles(e)) return
  depth++
  visible.value = true
}
function onLeave(e: DragEvent) {
  if (!hasFiles(e)) return
  depth = Math.max(0, depth - 1)
  if (depth === 0) visible.value = false
}
function onOver(e: DragEvent) {
  if (!hasFiles(e)) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
}
function onDrop(e: DragEvent) {
  depth = 0
  visible.value = false
  if (!hasFiles(e)) return
  e.preventDefault()
  const files = [...(e.dataTransfer?.files ?? [])]
  if (files.length) void uploads.upload(files, ui.currentFolderId)
}
function reset() {
  depth = 0
  visible.value = false
}

onMounted(() => {
  window.addEventListener('dragenter', onEnter)
  window.addEventListener('dragleave', onLeave)
  window.addEventListener('dragover', onOver)
  window.addEventListener('drop', onDrop)
  window.addEventListener('dragend', reset)
  // folder tiles stop propagation on drop; make sure the overlay still hides
  window.addEventListener('drop', reset, true)
})
onBeforeUnmount(() => {
  window.removeEventListener('dragenter', onEnter)
  window.removeEventListener('dragleave', onLeave)
  window.removeEventListener('dragover', onOver)
  window.removeEventListener('drop', onDrop)
  window.removeEventListener('dragend', reset)
  window.removeEventListener('drop', reset, true)
})
</script>

<template>
  <Transition
    enter-active-class="transition-opacity duration-150 ease-out"
    leave-active-class="transition-opacity duration-150 ease-out"
    enter-from-class="opacity-0"
    leave-to-class="opacity-0"
  >
    <div v-if="visible" class="pointer-events-none fixed inset-0 z-[80] p-3" aria-hidden="true">
      <div
        class="flex h-full w-full flex-col items-center justify-center rounded-2xl border-2 border-dashed border-ring bg-background/80 backdrop-blur-sm"
      >
        <div class="mb-4 flex size-14 items-center justify-center rounded-2xl bg-primary text-primary-foreground shadow-lg">
          <UploadCloud class="size-7" />
        </div>
        <p class="text-lg font-semibold tracking-tight">{{ t('upload.dropTitle') }}</p>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('upload.dropBody') }}</p>
        <p v-if="target" class="mt-3 rounded-md bg-primary-soft px-2 py-1 text-xs font-medium text-primary-text">
          {{ t('upload.dropInto', { name: target }) }}
        </p>
      </div>
    </div>
  </Transition>
</template>
