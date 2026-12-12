<script setup lang="ts">
import { ChevronDown, ChevronUp, Plus, X } from '@lucide/vue'
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AutomationAction, AutomationInput, ConditionNode, FieldInfo } from '@/api/automations'
import type { Correspondent, DocumentType, Folder, Tag, User } from '@/api'
import type { Destination } from '@/api/automations'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import {
  ACTION_OPTIONS,
  CONDITION_FIELDS,
  NO_VALUE,
  OPERATORS,
  SOURCES,
  TEMPLATE_VARIABLES,
  TRIGGER_OPTIONS,
  controlClass,
  defaultActionParams,
} from './options'

const rule = defineModel<AutomationInput>({ required: true })

defineProps<{
  tags: Tag[]
  folders: Folder[]
  correspondents: Correspondent[]
  documentTypes: DocumentType[]
  users: User[]
  destinations: Destination[]
  fields: FieldInfo[]
}>()

const { t } = useI18n()

function msg(key: string): string {
  return (t as unknown as (k: string) => string)(key)
}

function ensureConditions() {
  const c = rule.value.conditions
  if (!c) {
    rule.value.conditions = { op: 'and', items: [] }
    return
  }
  if (c.field && !c.items?.length) {
    rule.value.conditions = { op: 'and', items: [{ field: c.field, operator: c.operator, value: c.value, key: c.key }] }
    return
  }
  if (!c.items) c.items = []
  if (c.op !== 'and' && c.op !== 'or') c.op = 'and'
}

watch(rule, ensureConditions, { immediate: true })

const conditions = computed(() => rule.value.conditions)

function setTrigger(type: string) {
  rule.value.trigger = { type }
  if (type === 'date.reached') rule.value.trigger = { type, field: 'documentDate', offset: '-30d' }
  if (type === 'schedule') rule.value.trigger = { type, cron: '0 8 * * 1', mode: 'digest' }
}

const offsetPresets = ['', '-1d', '-7d', '-14d', '-30d']
const offsetChoice = computed(() => {
  const off = rule.value.trigger.offset ?? ''
  return offsetPresets.includes(off) ? off : 'custom'
})

function setOffset(value: string) {
  if (value === 'custom') {
    if (offsetPresets.includes(rule.value.trigger.offset ?? '')) rule.value.trigger.offset = '-10d'
    return
  }
  rule.value.trigger.offset = value
}

function toggleSource(id: string) {
  const cur = new Set(rule.value.trigger.sources ?? [])
  if (cur.has(id)) cur.delete(id)
  else cur.add(id)
  rule.value.trigger.sources = [...cur]
}

function addCondition() {
  conditions.value.items!.push({ field: 'correspondent', operator: 'is', value: [] })
}

function setCondField(item: ConditionNode, field: string) {
  item.field = field
  item.operator = OPERATORS[field]?.[0] ?? 'is'
  item.value = field === 'size' ? 0 : field === 'filename' || field === 'title' || field === 'content' ? '' : []
  item.key = field === 'customField' ? '' : undefined
}

function listValue(item: ConditionNode): string[] {
  if (Array.isArray(item.value)) return item.value.map(String)
  if (typeof item.value === 'string' && item.value) return [item.value]
  return []
}

function toggleList(item: ConditionNode, id: string) {
  const cur = new Set(listValue(item))
  if (cur.has(id)) cur.delete(id)
  else cur.add(id)
  item.value = [...cur]
}

function stringValue(item: ConditionNode): string {
  if (Array.isArray(item.value)) return String(item.value[0] ?? '')
  if (item.value == null) return ''
  return String(item.value)
}

function addAction() {
  rule.value.actions.push({ type: 'notify', params: defaultActionParams('notify') })
}

function setActionType(action: AutomationAction, type: string) {
  action.type = type
  action.params = defaultActionParams(type)
}

function moveAction(index: number, dir: -1 | 1) {
  const next = index + dir
  const items = rule.value.actions
  if (next < 0 || next >= items.length) return
  const [row] = items.splice(index, 1)
  items.splice(next, 0, row!)
}

function p(action: AutomationAction): Record<string, unknown> {
  if (!action.params) action.params = {}
  return action.params
}

function notifyMode(action: AutomationAction): string {
  const params = p(action)
  if (params.destinationId) return 'destination'
  if (params.allUsers === true) return 'everyone'
  return 'people'
}

function setNotifyMode(action: AutomationAction, mode: string) {
  const params = p(action)
  params.destinationId = ''
  params.allUsers = mode === 'everyone'
  if (mode !== 'people') params.userIds = []
}

function userIds(action: AutomationAction): string[] {
  const v = p(action).userIds
  return Array.isArray(v) ? v.map(String) : []
}

function toggleUser(action: AutomationAction, id: string) {
  const cur = new Set(userIds(action))
  if (cur.has(id)) cur.delete(id)
  else cur.add(id)
  p(action).userIds = [...cur]
}

function tagIds(action: AutomationAction): string[] {
  const v = p(action).tagIds
  return Array.isArray(v) ? v.map(String) : []
}

function toggleTag(action: AutomationAction, id: string) {
  const cur = new Set(tagIds(action))
  if (cur.has(id)) cur.delete(id)
  else cur.add(id)
  p(action).tagIds = [...cur]
}

function appendVar(action: AutomationAction, key: string, variable: string) {
  const params = p(action)
  const cur = typeof params[key] === 'string' ? params[key] : ''
  params[key] = `${cur}{{${variable}}}`
}

const offsetLabel: Record<string, string> = {
  '': 'automations.offsetOn',
  '-1d': 'automations.offset1',
  '-7d': 'automations.offset7',
  '-14d': 'automations.offset14',
  '-30d': 'automations.offset30',
  custom: 'automations.offsetCustom',
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <section class="rounded-xl border border-border bg-card p-4 shadow-xs sm:p-5" aria-labelledby="when-heading">
      <h2 id="when-heading" class="text-[15px] font-semibold tracking-tight">{{ t('automations.when') }}</h2>
      <label class="mt-3 block">
        <span class="sr-only">{{ t('automations.when') }}</span>
        <select :class="controlClass" :value="rule.trigger.type" @change="setTrigger(($event.target as HTMLSelectElement).value)">
          <option v-for="[value, key] in TRIGGER_OPTIONS" :key="value" :value="value">{{ t(key) }}</option>
        </select>
      </label>

      <div v-if="rule.trigger.type === 'document.added'" class="mt-4">
        <p class="mb-2 text-[13px] font-medium">{{ t('automations.sources') }}</p>
        <div class="flex flex-wrap gap-2">
          <label v-for="source in SOURCES" :key="source" class="inline-flex h-9 items-center gap-2 rounded-lg border border-border px-2.5 text-sm">
            <Checkbox :model-value="(rule.trigger.sources ?? []).includes(source)" @update:model-value="toggleSource(source)" />
            {{ source }}
          </label>
        </div>
        <p class="mt-1.5 text-xs text-muted-foreground">{{ t('automations.anySource') }}</p>
      </div>

      <div v-else-if="rule.trigger.type === 'document.tagged'" class="mt-4">
        <p class="mb-2 text-[13px] font-medium">{{ t('automations.tags') }}</p>
        <div class="max-h-36 space-y-1 overflow-y-auto rounded-lg border border-border p-2">
          <label v-for="tag in tags" :key="tag.id" class="flex h-8 items-center gap-2 text-sm">
            <Checkbox
              :model-value="(rule.trigger.tagIds ?? []).includes(tag.id)"
              @update:model-value="
                () => {
                  const cur = new Set(rule.trigger.tagIds ?? [])
                  cur.has(tag.id) ? cur.delete(tag.id) : cur.add(tag.id)
                  rule.trigger.tagIds = [...cur]
                }
              "
            />
            {{ tag.name }}
          </label>
        </div>
      </div>

      <div v-else-if="rule.trigger.type === 'document.moved'" class="mt-4 space-y-3">
        <label class="block">
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.folder') }}</span>
          <select v-model="rule.trigger.folderId" :class="controlClass">
            <option value="">{{ t('automations.anySource') }}</option>
            <option v-for="folder in folders" :key="folder.id" :value="folder.id">{{ folder.path }}</option>
          </select>
        </label>
        <label class="flex items-center gap-2 text-sm">
          <Checkbox
            :model-value="!!rule.trigger.includeSubfolders"
            @update:model-value="rule.trigger.includeSubfolders = $event === true"
          />
          {{ t('automations.includeSubfolders') }}
        </label>
      </div>

      <div v-else-if="rule.trigger.type === 'field.changed' || rule.trigger.type === 'date.reached'" class="mt-4 space-y-3">
        <label class="block">
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.dateField') }}</span>
          <select v-model="rule.trigger.field" :class="controlClass">
            <option value="documentDate">{{ t('automations.documentDate') }}</option>
            <option v-for="field in fields" :key="field.key" :value="field.key">{{ field.name }}</option>
          </select>
        </label>
        <div v-if="rule.trigger.type === 'date.reached'" class="grid gap-3 sm:grid-cols-2">
          <label class="block">
            <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.offset') }}</span>
            <select :class="controlClass" :value="offsetChoice" @change="setOffset(($event.target as HTMLSelectElement).value)">
              <option v-for="(key, value) in offsetLabel" :key="value" :value="value">{{ msg(key) }}</option>
            </select>
          </label>
          <label v-if="offsetChoice === 'custom'" class="block">
            <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.offsetCustom') }}</span>
            <input v-model="rule.trigger.offset" :class="controlClass" placeholder="-30d" />
            <span class="mt-1 block text-xs text-muted-foreground">{{ t('automations.offsetHint') }}</span>
          </label>
        </div>
      </div>

      <div v-else-if="rule.trigger.type === 'schedule'" class="mt-4 grid gap-3 sm:grid-cols-2">
        <label class="block">
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.cron') }}</span>
          <input v-model="rule.trigger.cron" :class="controlClass" placeholder="0 8 * * 1" spellcheck="false" />
        </label>
        <label class="block">
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.mode') }}</span>
          <select v-model="rule.trigger.mode" :class="controlClass">
            <option value="digest">{{ t('automations.modeDigest') }}</option>
            <option value="each">{{ t('automations.modeEach') }}</option>
            <option value="once">{{ t('automations.modeOnce') }}</option>
          </select>
        </label>
      </div>
    </section>

    <section class="rounded-xl border border-border bg-card p-4 shadow-xs sm:p-5" aria-labelledby="if-heading">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 id="if-heading" class="text-[15px] font-semibold tracking-tight">{{ t('automations.if') }}</h2>
        <select v-model="conditions.op" :class="[controlClass, 'w-auto']">
          <option value="and">{{ t('automations.matchAll') }}</option>
          <option value="or">{{ t('automations.matchAny') }}</option>
        </select>
      </div>
      <p v-if="!conditions.items?.length" class="mt-3 text-sm text-muted-foreground">{{ t('automations.noConditions') }}</p>
      <ul v-else class="mt-3 flex flex-col gap-3">
        <li v-for="(item, index) in conditions.items" :key="index" class="rounded-lg border border-border p-3">
          <div v-if="item.items && !item.field" class="text-sm text-muted-foreground">{{ t('automations.matchAll') }}</div>
          <div v-else class="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
            <select :class="controlClass" :value="item.field" @change="setCondField(item, ($event.target as HTMLSelectElement).value)">
              <option v-for="[value, key] in CONDITION_FIELDS" :key="value" :value="value">{{ t(key) }}</option>
            </select>
            <select v-model="item.operator" :class="controlClass">
              <option v-for="op in OPERATORS[item.field || ''] ?? []" :key="op" :value="op">{{ msg(`automations.op.${op}`) }}</option>
            </select>
            <Button variant="ghost" size="icon" :aria-label="t('automations.remove')" @click="conditions.items!.splice(index, 1)">
              <X />
            </Button>
          </div>
          <label v-if="item.field === 'customField'" class="mt-2 block">
            <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.customKey') }}</span>
            <select v-if="fields.length" v-model="item.key" :class="controlClass">
              <option value="">{{ t('automations.pick') }}</option>
              <option v-for="field in fields" :key="field.key" :value="field.key">{{ field.name }}</option>
            </select>
            <input v-else v-model="item.key" :class="controlClass" placeholder="expiry_date" />
          </label>
          <div v-if="item.field && !NO_VALUE.has(item.operator || '')" class="mt-2">
            <div v-if="item.field === 'source'" class="flex flex-wrap gap-2">
              <label v-for="source in SOURCES" :key="source" class="inline-flex items-center gap-2 text-sm">
                <Checkbox :model-value="listValue(item).includes(source)" @update:model-value="toggleList(item, source)" />
                {{ source }}
              </label>
            </div>
            <select
              v-else-if="item.field === 'folder'"
              :class="controlClass"
              :value="stringValue(item)"
              @change="item.value = ($event.target as HTMLSelectElement).value"
            >
              <option value="">{{ t('automations.pick') }}</option>
              <option v-for="folder in folders" :key="folder.id" :value="folder.id">{{ folder.path }}</option>
            </select>
            <div v-else-if="item.field === 'tags'" class="max-h-32 space-y-1 overflow-y-auto">
              <label v-for="tag in tags" :key="tag.id" class="flex h-8 items-center gap-2 text-sm">
                <Checkbox :model-value="listValue(item).includes(tag.id)" @update:model-value="toggleList(item, tag.id)" />
                {{ tag.name }}
              </label>
            </div>
            <div v-else-if="item.field === 'correspondent'" class="max-h-32 space-y-1 overflow-y-auto">
              <label v-for="person in correspondents" :key="person.id" class="flex h-8 items-center gap-2 text-sm">
                <Checkbox :model-value="listValue(item).includes(person.id)" @update:model-value="toggleList(item, person.id)" />
                {{ person.name }}
              </label>
            </div>
            <div v-else-if="item.field === 'documentType'" class="max-h-32 space-y-1 overflow-y-auto">
              <label v-for="kind in documentTypes" :key="kind.id" class="flex h-8 items-center gap-2 text-sm">
                <Checkbox :model-value="listValue(item).includes(kind.id)" @update:model-value="toggleList(item, kind.id)" />
                {{ kind.name }}
              </label>
            </div>
            <input
              v-else-if="item.field === 'size'"
              :class="controlClass"
              type="number"
              min="0"
              :value="Number(item.value) || 0"
              @input="item.value = Number(($event.target as HTMLInputElement).value)"
            />
            <input v-else :class="controlClass" :value="stringValue(item)" @input="item.value = ($event.target as HTMLInputElement).value" />
          </div>
        </li>
      </ul>
      <Button class="mt-3" variant="secondary" size="sm" @click="addCondition"><Plus /> {{ t('automations.addCondition') }}</Button>
    </section>

    <section class="rounded-xl border border-border bg-card p-4 shadow-xs sm:p-5" aria-labelledby="then-heading">
      <h2 id="then-heading" class="text-[15px] font-semibold tracking-tight">{{ t('automations.then') }}</h2>
      <ol class="mt-3 flex flex-col gap-3">
        <li v-for="(action, index) in rule.actions" :key="index" class="rounded-lg border border-border p-3">
          <div class="flex items-center gap-2">
            <select :class="controlClass" :value="action.type" @change="setActionType(action, ($event.target as HTMLSelectElement).value)">
              <option v-for="[value, key] in ACTION_OPTIONS" :key="value" :value="value">{{ t(key) }}</option>
            </select>
            <Button variant="ghost" size="icon-sm" :aria-label="t('automations.moveUp')" :disabled="index === 0" @click="moveAction(index, -1)">
              <ChevronUp />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              :aria-label="t('automations.moveDown')"
              :disabled="index === rule.actions.length - 1"
              @click="moveAction(index, 1)"
            >
              <ChevronDown />
            </Button>
            <Button variant="ghost" size="icon-sm" :aria-label="t('automations.remove')" @click="rule.actions.splice(index, 1)">
              <X />
            </Button>
          </div>

          <div v-if="action.type === 'addTags' || action.type === 'removeTags'" class="mt-3 max-h-36 space-y-1 overflow-y-auto">
            <label v-for="tag in tags" :key="tag.id" class="flex h-8 items-center gap-2 text-sm">
              <Checkbox :model-value="tagIds(action).includes(tag.id)" @update:model-value="toggleTag(action, tag.id)" />
              {{ tag.name }}
            </label>
          </div>

          <label v-else-if="action.type === 'setFolder'" class="mt-3 block">
            <span class="sr-only">{{ t('automations.folder') }}</span>
            <select
              :class="controlClass"
              :value="typeof p(action).folderId === 'string' ? p(action).folderId : ''"
              @change="p(action).folderId = ($event.target as HTMLSelectElement).value || null"
            >
              <option value="">{{ t('automations.clearValue') }}</option>
              <option v-for="folder in folders" :key="folder.id" :value="folder.id">{{ folder.path }}</option>
            </select>
          </label>

          <label v-else-if="action.type === 'setCorrespondent'" class="mt-3 block">
            <select
              :class="controlClass"
              :value="typeof p(action).correspondentId === 'string' ? p(action).correspondentId : ''"
              @change="p(action).correspondentId = ($event.target as HTMLSelectElement).value || null"
            >
              <option value="">{{ t('automations.clearValue') }}</option>
              <option v-for="person in correspondents" :key="person.id" :value="person.id">{{ person.name }}</option>
            </select>
          </label>

          <label v-else-if="action.type === 'setDocumentType'" class="mt-3 block">
            <select
              :class="controlClass"
              :value="typeof p(action).documentTypeId === 'string' ? p(action).documentTypeId : ''"
              @change="p(action).documentTypeId = ($event.target as HTMLSelectElement).value || null"
            >
              <option value="">{{ t('automations.clearValue') }}</option>
              <option v-for="kind in documentTypes" :key="kind.id" :value="kind.id">{{ kind.name }}</option>
            </select>
          </label>

          <label v-else-if="action.type === 'setTitle' || action.type === 'addNote'" class="mt-3 block">
            <span class="mb-1.5 block text-[13px] font-medium">{{ action.type === 'setTitle' ? t('automations.messageTitle') : t('automations.actNote') }}</span>
            <textarea
              rows="2"
              class="w-full rounded-lg border border-input bg-background px-2.5 py-2 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20"
              :value="String(p(action).template ?? '')"
              @input="p(action).template = ($event.target as HTMLTextAreaElement).value"
            />
            <p class="mt-1 text-xs text-muted-foreground">{{ t('automations.templateHint') }}</p>
            <div class="mt-2 flex flex-wrap gap-1">
              <button
                v-for="variable in TEMPLATE_VARIABLES"
                :key="variable"
                type="button"
                class="rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground hover:text-foreground"
                @click="appendVar(action, 'template', variable)"
              >
                {{ '\{\{' + variable + '\}\}' }}
              </button>
            </div>
          </label>

          <div v-else-if="action.type === 'notify'" class="mt-3 space-y-3">
            <label class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.who') }}</span>
              <select :class="controlClass" :value="notifyMode(action)" @change="setNotifyMode(action, ($event.target as HTMLSelectElement).value)">
                <option value="people">{{ t('automations.whoPeople') }}</option>
                <option value="everyone">{{ t('automations.whoEveryone') }}</option>
                <option value="destination">{{ t('automations.whoDestination') }}</option>
              </select>
            </label>
            <div v-if="notifyMode(action) === 'people'" class="max-h-32 space-y-1 overflow-y-auto">
              <label v-for="user in users" :key="user.id" class="flex h-8 items-center gap-2 text-sm">
                <Checkbox :model-value="userIds(action).includes(user.id)" @update:model-value="toggleUser(action, user.id)" />
                {{ user.displayName || user.username }}
              </label>
            </div>
            <label v-else-if="notifyMode(action) === 'destination'" class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.destination') }}</span>
              <select
                :class="controlClass"
                :value="String(p(action).destinationId ?? '')"
                @change="p(action).destinationId = ($event.target as HTMLSelectElement).value"
              >
                <option value="">{{ t('automations.pick') }}</option>
                <option v-for="dest in destinations" :key="dest.id" :value="dest.id">{{ dest.name }}</option>
              </select>
            </label>
            <label class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.priority') }}</span>
              <select
                :class="controlClass"
                :value="String(p(action).priority ?? 'normal')"
                @change="p(action).priority = ($event.target as HTMLSelectElement).value"
              >
                <option value="low">{{ t('automations.priorityLow') }}</option>
                <option value="normal">{{ t('automations.priorityNormal') }}</option>
                <option value="high">{{ t('automations.priorityHigh') }}</option>
              </select>
            </label>
            <label class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.messageTitle') }}</span>
              <input
                :class="controlClass"
                :value="String(p(action).title ?? '')"
                @input="p(action).title = ($event.target as HTMLInputElement).value"
              />
            </label>
            <label class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.messageBody') }}</span>
              <textarea
                rows="2"
                class="w-full rounded-lg border border-input bg-background px-2.5 py-2 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20"
                :value="String(p(action).message ?? '')"
                @input="p(action).message = ($event.target as HTMLTextAreaElement).value"
              />
              <p class="mt-1 text-xs text-muted-foreground">{{ t('automations.templateHint') }}</p>
              <div class="mt-2 flex flex-wrap gap-1">
                <button
                  v-for="variable in TEMPLATE_VARIABLES"
                  :key="variable"
                  type="button"
                  class="rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground hover:text-foreground"
                  @click="appendVar(action, 'message', variable)"
                >
                  {{ '\{\{' + variable + '\}\}' }}
                </button>
              </div>
            </label>
          </div>

          <div v-else-if="action.type === 'webhook'" class="mt-3 space-y-3">
            <label class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.webhookUrl') }}</span>
              <input
                :class="controlClass"
                type="url"
                placeholder="https://"
                :value="String(p(action).url ?? '')"
                @input="p(action).url = ($event.target as HTMLInputElement).value"
              />
            </label>
            <label class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.webhookMethod') }}</span>
              <select
                :class="controlClass"
                :value="String(p(action).method || 'POST')"
                @change="p(action).method = ($event.target as HTMLSelectElement).value"
              >
                <option>POST</option>
                <option>PUT</option>
                <option>PATCH</option>
              </select>
            </label>
            <label class="block">
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.bodyTemplate') }}</span>
              <textarea
                rows="3"
                spellcheck="false"
                class="w-full rounded-lg border border-input bg-background px-2.5 py-2 font-mono text-xs shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20"
                :value="String(p(action).bodyTemplate ?? '')"
                @input="p(action).bodyTemplate = ($event.target as HTMLTextAreaElement).value"
              />
              <span class="mt-1 block text-xs text-muted-foreground">{{ t('automations.bodyOptional') }}</span>
            </label>
          </div>
          <p v-else-if="action.type === 'applySuggestions'" class="mt-3 text-xs text-muted-foreground">{{ t('automations.applySuggestionsHint') }}</p>
        </li>
      </ol>
      <Button class="mt-3" variant="secondary" size="sm" @click="addAction"><Plus /> {{ t('automations.addAction') }}</Button>
    </section>
  </div>
</template>
