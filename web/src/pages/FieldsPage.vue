<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { FieldType, KindField } from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import { notify, notifyError } from '@/lib/notify'
import { queryClient, useDocumentTypes, useFields, useKindFields } from '@/queries'
import { qk } from '@/queries/keys'

const { t } = useI18n()
const fields = useFields()
const kinds = useDocumentTypes()
const name = ref('')
const type = ref<FieldType>('text')
const kindId = ref('')
const draft = ref<KindField[]>([])
const types: FieldType[] = ['text', 'longtext', 'number', 'money', 'date', 'boolean', 'url', 'select', 'multiselect']

const kindFields = useKindFields(() => kindId.value || undefined)
watch(
  kinds.data,
  (list) => {
    if (!kindId.value && list?.length) kindId.value = list[0]!.id
  },
  { immediate: true },
)
watch(
  kindFields.data,
  (list) => {
    draft.value = (list ?? []).map((f) => ({ ...f }))
  },
  { immediate: true },
)

function typeLabel(value: string) {
  const key = `fields.types.${value}`
  return t(key)
}

async function create() {
  const trimmed = name.value.trim()
  if (!trimmed) return
  try {
    await api.fields.create({ name: trimmed, type: type.value })
    name.value = ''
    await queryClient.invalidateQueries({ queryKey: qk.fields })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

function included(id: string) {
  return draft.value.some((f) => f.fieldId === id)
}

function toggle(id: string, on: boolean) {
  if (on) draft.value = [...draft.value, { fieldId: id, required: false, position: draft.value.length }]
  else draft.value = draft.value.filter((f) => f.fieldId !== id)
}

function setRequired(id: string, on: boolean) {
  draft.value = draft.value.map((f) => (f.fieldId === id ? { ...f, required: on } : f))
}

async function saveKind() {
  if (!kindId.value) return
  try {
    await api.fields.setForKind(
      kindId.value,
      draft.value.map((f, i) => ({ fieldId: f.fieldId, required: f.required, position: i })),
    )
    notify(t('fields.saved'))
    await queryClient.invalidateQueries({ queryKey: qk.kindFields(kindId.value) })
    await queryClient.invalidateQueries({ queryKey: qk.fields })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function remove(id: string) {
  await api.fields.remove(id)
  await queryClient.invalidateQueries({ queryKey: qk.fields })
}
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8">
    <PageHeader :title="t('fields.title')" :subtitle="t('fields.subtitle')" />
    <form class="mb-6 flex flex-wrap items-end gap-2" @submit.prevent="create">
      <label class="flex min-w-40 flex-1 flex-col gap-1 text-xs text-muted-foreground">
        {{ t('fields.name') }}
        <Input v-model="name" required />
      </label>
      <label class="flex flex-col gap-1 text-xs text-muted-foreground">
        {{ t('fields.type') }}
        <select v-model="type" class="h-9 rounded-lg border border-input bg-background px-2 text-sm">
          <option v-for="item in types" :key="item" :value="item">{{ typeLabel(item) }}</option>
        </select>
      </label>
      <Button type="submit">{{ t('fields.new') }}</Button>
    </form>

    <ul class="mb-8 divide-y divide-border rounded-xl border border-border bg-card">
      <li v-for="field in fields.data.value" :key="field.id" class="flex items-center gap-3 px-4 py-3 text-sm">
        <div class="min-w-0 flex-1">
          <div class="truncate font-medium">{{ field.name }}</div>
          <div class="text-xs text-muted-foreground">{{ field.key }} · {{ typeLabel(field.type) }}</div>
        </div>
        <Button variant="ghost" size="sm" @click="remove(field.id)">{{ t('common.delete') }}</Button>
      </li>
      <li v-if="fields.isSuccess.value && !fields.data.value?.length" class="px-4 py-6 text-sm text-muted-foreground">{{ t('fields.empty') }}</li>
    </ul>

    <section class="rounded-xl border border-border bg-card p-4">
      <h2 class="text-[15px] font-semibold tracking-tight">{{ t('fields.kindTemplate') }}</h2>
      <p class="mt-1 mb-3 text-sm text-muted-foreground">{{ t('fields.kindBody') }}</p>
      <select v-model="kindId" class="mb-3 h-9 w-full rounded-lg border border-input bg-background px-2 text-sm">
        <option v-for="kind in kinds.data.value" :key="kind.id" :value="kind.id">{{ kind.name }}</option>
      </select>
      <ul class="flex flex-col gap-2">
        <li v-for="field in fields.data.value" :key="field.id" class="flex items-center gap-3 text-sm">
          <Checkbox :model-value="included(field.id)" :aria-label="field.name" @update:model-value="toggle(field.id, $event === true)" />
          <span class="flex-1">{{ field.name }}</span>
          <label v-if="included(field.id)" class="flex items-center gap-2 text-xs text-muted-foreground">
            <Checkbox :model-value="draft.find((f) => f.fieldId === field.id)?.required === true" @update:model-value="setRequired(field.id, $event === true)" />
            {{ t('common.required') }}
          </label>
        </li>
      </ul>
      <Button class="mt-4" @click="saveKind">{{ t('fields.save') }}</Button>
    </section>
  </div>
</template>
