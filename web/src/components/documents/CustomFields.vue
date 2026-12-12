<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Document, FieldDefinition } from '@/api'
import Input from '@/components/ui/Input.vue'
import Textarea from '@/components/ui/Textarea.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import { updateDocument } from '@/composables/useDocumentActions'
import { useFields, useKindFields } from '@/queries'
import { cn } from '@/lib/utils'

const props = defineProps<{ doc: Document }>()
const { t } = useI18n()
const defs = useFields()
const kind = useKindFields(() => props.doc.documentTypeId)

const drafts = reactive<Record<string, string>>({})

const rows = computed(() => {
  const all = defs.data.value ?? []
  const byId = new Map(all.map((f) => [f.id, f]))
  const seen = new Set<string>()
  const out: { field: FieldDefinition; required: boolean }[] = []
  for (const entry of [...(kind.data.value ?? [])].sort((a, b) => a.position - b.position)) {
    const field = byId.get(entry.fieldId)
    if (!field) continue
    seen.add(field.id)
    out.push({ field, required: entry.required })
  }
  for (const field of all) {
    if (seen.has(field.id)) continue
    if (props.doc.fields && Object.prototype.hasOwnProperty.call(props.doc.fields, field.id)) out.push({ field, required: false })
  }
  return out
})

const extra = computed(() => {
  const shown = new Set(rows.value.map((r) => r.field.id))
  return (defs.data.value ?? []).filter((f) => !shown.has(f.id))
})

function raw(field: FieldDefinition): unknown {
  return props.doc.fields?.[field.id]
}

function display(field: FieldDefinition): string {
  const value = raw(field)
  if (value === null || value === undefined) return ''
  if (field.type === 'money' && value && typeof value === 'object' && 'amount' in value) return String((value as { amount: number }).amount)
  if (Array.isArray(value)) return value.join(', ')
  return String(value)
}

watch(
  () => [props.doc.id, props.doc.fields, rows.value.map((r) => r.field.id).join()] as const,
  () => {
    for (const row of rows.value) drafts[row.field.id] = display(row.field)
  },
  { immediate: true },
)

function missing(field: FieldDefinition, required: boolean) {
  const value = raw(field)
  const empty = value === null || value === undefined || value === ''
  return (props.doc.missingFields ?? []).includes(field.id) || (required && empty)
}

function payload(field: FieldDefinition, text: string): unknown {
  const trimmed = text.trim()
  if (!trimmed) return null
  if (field.type === 'number') return Number(trimmed)
  if (field.type === 'money') return { amount: Number(trimmed), currency: field.options?.currency || 'USD' }
  if (field.type === 'boolean') return trimmed === 'true'
  if (field.type === 'multiselect') return trimmed.split(',').map((p) => p.trim()).filter(Boolean)
  return trimmed
}

async function commit(field: FieldDefinition) {
  const next = payload(field, drafts[field.id] ?? '')
  const prev = raw(field)
  if (JSON.stringify(next) === JSON.stringify(prev ?? null) || (next === null && (prev === undefined || prev === null || prev === ''))) return
  await updateDocument(props.doc.id, { fields: { [field.id]: next } })
}

async function commitBool(field: FieldDefinition, on: boolean) {
  await updateDocument(props.doc.id, { fields: { [field.id]: on } })
}

async function add(id: string) {
  await updateDocument(props.doc.id, { fields: { [id]: '' } })
}
</script>

<template>
  <section v-if="rows.length || extra.length" class="flex flex-col gap-2">
    <h2 class="text-xs font-medium text-muted-foreground">{{ t('document.customFields') }}</h2>
    <div v-for="row in rows" :key="row.field.id" class="flex flex-col gap-1">
      <label class="flex items-center gap-1 text-[13px] text-muted-foreground" :for="`field-${row.field.id}`">
        {{ row.field.name }}
        <span v-if="row.required" class="text-destructive">*</span>
        <span v-if="missing(row.field, row.required)" class="text-[11px] text-destructive">{{ t('fields.missing') }}</span>
      </label>
      <Checkbox
        v-if="row.field.type === 'boolean'"
        :model-value="raw(row.field) === true"
        :aria-label="row.field.name"
        @update:model-value="commitBool(row.field, $event === true)"
      />
      <Textarea
        v-else-if="row.field.type === 'longtext'"
        :id="`field-${row.field.id}`"
        v-model="drafts[row.field.id]"
        rows="2"
        @blur="commit(row.field)"
      />
      <select
        v-else-if="row.field.type === 'select'"
        :id="`field-${row.field.id}`"
        v-model="drafts[row.field.id]"
        :class="cn('h-9 rounded-lg border border-input bg-background px-3 text-sm', missing(row.field, row.required) && 'border-destructive')"
        @change="commit(row.field)"
      >
        <option value="">{{ t('common.none') }}</option>
        <option v-for="choice in row.field.options?.choices ?? []" :key="choice" :value="choice">{{ choice }}</option>
      </select>
      <Input
        v-else
        :id="`field-${row.field.id}`"
        v-model="drafts[row.field.id]"
        :type="row.field.type === 'date' ? 'date' : row.field.type === 'number' || row.field.type === 'money' ? 'number' : row.field.type === 'url' ? 'url' : 'text'"
        :invalid="missing(row.field, row.required)"
        :placeholder="row.field.type === 'multiselect' ? t('fields.choicesHint') : undefined"
        @blur="commit(row.field)"
      />
    </div>
    <label v-if="extra.length" class="text-[13px] text-muted-foreground">
      {{ t('fields.add') }}
      <select class="mt-1 h-9 w-full rounded-lg border border-input bg-background px-2 text-sm" @change="add(($event.target as HTMLSelectElement).value); ($event.target as HTMLSelectElement).value = ''">
        <option value="">{{ t('common.none') }}</option>
        <option v-for="field in extra" :key="field.id" :value="field.id">{{ field.name }}</option>
      </select>
    </label>
  </section>
</template>
