<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Dialog from '@/components/ui/Dialog.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'

const props = defineProps<{
  title: string
  description?: string
  label: string
  placeholder?: string
  initial?: string
  confirmLabel: string
}>()
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ submit: [value: string] }>()
const { t } = useI18n()

const value = ref('')
const input = ref<InstanceType<typeof Input>>()
const busy = ref(false)

watch(open, async (o) => {
  if (!o) return
  value.value = props.initial ?? ''
  busy.value = false
  await nextTick()
  input.value?.select()
})

function onSubmit() {
  const v = value.value.trim()
  if (!v) return
  emit('submit', v)
}

defineExpose({ setBusy: (b: boolean) => (busy.value = b) })
</script>

<template>
  <Dialog v-model:open="open" :title="title" :description="description" size="sm">
    <form id="prompt-form" class="flex flex-col gap-2 pb-1" @submit.prevent="onSubmit">
      <Label for="prompt-input">{{ label }}</Label>
      <Input id="prompt-input" ref="input" v-model="value" :placeholder="placeholder" autocomplete="off" maxlength="200" />
    </form>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button type="submit" form="prompt-form" :disabled="!value.trim()" :loading="busy">{{ confirmLabel }}</Button>
    </template>
  </Dialog>
</template>
