<script setup lang="ts">
import { Pencil } from '@lucide/vue'
import { nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{ value: string }>()
const emit = defineEmits<{ save: [value: string] }>()
const { t } = useI18n()

const editing = ref(false)
const draft = ref('')
const input = ref<HTMLInputElement>()

async function start() {
  draft.value = props.value
  editing.value = true
  await nextTick()
  input.value?.select()
}

function commit() {
  if (!editing.value) return
  editing.value = false
  const v = draft.value.trim()
  if (v && v !== props.value) emit('save', v)
}

function cancel() {
  editing.value = false
}
</script>

<template>
  <input
    v-if="editing"
    ref="input"
    v-model="draft"
    :aria-label="t('terms.title')"
    maxlength="300"
    class="h-9 w-full min-w-0 rounded-md border border-ring bg-background px-2 text-lg font-semibold tracking-tight outline-none ring-3 ring-ring/20"
    @keydown.enter.prevent="commit"
    @keydown.esc.prevent="cancel"
    @blur="commit"
  />
  <h1 v-else class="min-w-0">
    <button
      type="button"
      class="group -mx-2 flex h-9 max-w-[calc(100%+1rem)] items-center gap-2 rounded-md px-2 text-left outline-none hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring"
      :title="t('document.editTitle')"
      @click="start"
    >
      <span class="truncate text-lg font-semibold tracking-tight">{{ value || t('document.titlePlaceholder') }}</span>
      <Pencil class="size-3.5 shrink-0 text-subtle-foreground opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100" />
    </button>
  </h1>
</template>
