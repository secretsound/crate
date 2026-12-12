<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Dialog from '@/components/ui/Dialog.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import { createSavedView } from '@/composables/useSavedViewActions'

const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ query: string; view: string }>()
const { t } = useI18n()

const name = ref('')
const sidebar = ref(true)
const pin = ref(true)
const busy = ref(false)

watch(open, (on) => {
  if (!on) return
  name.value = ''
  sidebar.value = true
  pin.value = true
  busy.value = false
})

async function submit() {
  const trimmed = name.value.trim()
  if (!trimmed || busy.value) return
  busy.value = true
  const view = await createSavedView({
    name: trimmed,
    query: props.query,
    view: props.view,
    showInSidebar: sidebar.value,
    pinToDashboard: pin.value,
  })
  busy.value = false
  if (view) open.value = false
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('views.saveTitle')" :description="t('views.saveBody')" size="sm">
    <form id="save-view-form" class="flex flex-col gap-4" @submit.prevent="submit">
      <div class="flex flex-col gap-1.5">
        <Label for="save-view-name">{{ t('views.name') }}</Label>
        <Input id="save-view-name" v-model="name" :placeholder="t('views.namePlaceholder')" autocomplete="off" maxlength="80" />
      </div>
      <label class="flex items-center gap-2 text-sm">
        <Checkbox v-model="sidebar" />
        {{ t('views.showInSidebar') }}
      </label>
      <label class="flex items-center gap-2 text-sm">
        <Checkbox v-model="pin" />
        {{ t('views.pinToDashboard') }}
      </label>
    </form>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button type="submit" form="save-view-form" :disabled="!name.trim()" :loading="busy">{{ t('views.save') }}</Button>
    </template>
  </Dialog>
</template>
