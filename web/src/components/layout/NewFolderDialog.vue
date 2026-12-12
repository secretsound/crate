<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import PromptDialog from '@/components/common/PromptDialog.vue'
import { useFolders } from '@/queries'
import { useUi } from '@/stores/ui'
import { createFolder } from '@/composables/useFolderActions'
import { notify } from '@/lib/notify'

/** Global "New folder" dialog, opened via ui.requestNewFolder(). */
const { t } = useI18n()
const ui = useUi()
const router = useRouter()
const folders = useFolders()
const open = ref(false)
const dialog = ref<InstanceType<typeof PromptDialog>>()

watch(
  () => ui.newFolderRequest,
  (req) => {
    if (req) open.value = true
  },
)
watch(open, (o) => {
  if (!o) ui.newFolderRequest = null
})

const parentName = computed(() => {
  const id = ui.newFolderRequest?.parentId
  return id ? folders.data.value?.find((f) => f.id === id)?.name : undefined
})

async function submit(name: string) {
  dialog.value?.setBusy(true)
  const folder = await createFolder(name, ui.newFolderRequest?.parentId ?? null)
  dialog.value?.setBusy(false)
  if (!folder) return
  open.value = false
  notify(t('toasts.folderCreated'))
  if (router.currentRoute.value.name !== 'folders') {
    void router.push({ name: 'folders', params: { folderId: folder.id } })
  }
}
</script>

<template>
  <PromptDialog
    ref="dialog"
    v-model:open="open"
    :title="t('dialogs.newFolderTitle')"
    :description="parentName ? t('dialogs.newFolderIn', { name: parentName }) : undefined"
    :label="t('dialogs.folderName')"
    :placeholder="t('dialogs.folderNamePlaceholder')"
    :confirm-label="t('common.create')"
    @submit="submit"
  />
</template>
