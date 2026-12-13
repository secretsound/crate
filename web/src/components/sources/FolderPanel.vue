<script setup lang="ts">
import { FolderOpen, RefreshCw, Trash2 } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import type { FolderPostAction, FolderSource, ID } from '@/api'
import SourceAccessFields from '@/components/access/SourceAccessFields.vue'
import DestinationFields, { type Destination } from '@/components/capture/DestinationFields.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { spaceLabel } from '@/composables/useActiveSpace'
import { formatDateTime } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { qk, queryClient } from '@/queries'
import { useDirectory, useSpaces } from '@/queries/access'

const { t } = useI18n()
const list = useQuery({ queryKey: qk.folderSources, queryFn: () => api.sources.folders.list() })
const users = useDirectory()
const spaces = useSpaces()

const open = ref(false)
const editing = ref<FolderSource | null>(null)
const busy = ref(false)
const checking = ref(false)
const checkNote = ref('')
const name = ref('')
const path = ref('')
const enabled = ref(true)
const poll = ref('5')
const subdirs = ref(false)
const post = ref<FolderPostAction>('move')
const pattern = ref('')
const minAge = ref('5')
const ownerId = ref('')
const spaceId = ref('')
const dest = ref<Destination>({ folderId: null, documentTypeId: null, tagIds: [], entityIds: [] })

const locked = computed(() => !!editing.value?.pathLocked)
const items = computed(() => list.data.value?.items ?? [])

function blankDest(): Destination {
  return { folderId: null, documentTypeId: null, tagIds: [], entityIds: [] }
}

function startAdd() {
  editing.value = null
  name.value = ''
  path.value = ''
  enabled.value = true
  poll.value = '5'
  subdirs.value = false
  post.value = 'move'
  pattern.value = ''
  minAge.value = '5'
  ownerId.value = ''
  spaceId.value = ''
  dest.value = blankDest()
  checkNote.value = ''
  open.value = true
}

function startEdit(src: FolderSource) {
  editing.value = src
  name.value = src.name
  path.value = src.path
  enabled.value = src.enabled
  poll.value = String(src.pollSeconds)
  subdirs.value = src.subdirsAsFolders
  post.value = src.postAction
  pattern.value = src.pattern
  minAge.value = String(src.minAgeSeconds)
  ownerId.value = src.ownerId ?? ''
  spaceId.value = src.spaceId ?? ''
  dest.value = {
    folderId: src.folderId ?? null,
    documentTypeId: src.documentTypeId ?? null,
    tagIds: [...(src.tagIds ?? [])],
    entityIds: [...(src.entityIds ?? [])],
  }
  checkNote.value = ''
  open.value = true
}

function body() {
  const age = Number(minAge.value)
  const every = Number(poll.value)
  return {
    name: name.value.trim(),
    enabled: enabled.value,
    pollSeconds: Number.isFinite(every) && every > 0 ? every : 5,
    subdirsAsFolders: subdirs.value,
    postAction: post.value,
    pattern: pattern.value.trim(),
    minAgeSeconds: Number.isFinite(age) && age >= 0 ? age : 5,
    folderId: dest.value.folderId,
    documentTypeId: dest.value.documentTypeId,
    tagIds: dest.value.tagIds,
    entityIds: dest.value.entityIds,
    ownerId: (ownerId.value || null) as ID | null,
    spaceId: (spaceId.value || null) as ID | null,
  }
}

async function check() {
  checking.value = true
  checkNote.value = ''
  try {
    const res = await api.sources.folders.check({ path: path.value.trim(), postAction: post.value })
    path.value = res.path
    checkNote.value = t('sources.folders.checked')
  } catch (err) {
    notifyError(t('sources.folders.failed'), err)
  } finally {
    checking.value = false
  }
}

async function save() {
  busy.value = true
  try {
    const payload = body()
    if (editing.value) {
      await api.sources.folders.update(editing.value.id, locked.value ? payload : { ...payload, path: path.value.trim() })
    } else {
      await api.sources.folders.create({ ...payload, path: path.value.trim() })
    }
    notifySuccess(t('sources.folders.saved'))
    open.value = false
    await queryClient.invalidateQueries({ queryKey: qk.folderSources })
  } catch (err) {
    notifyError(t('sources.folders.failed'), err)
  } finally {
    busy.value = false
  }
}

async function toggle(src: FolderSource, on: boolean) {
  try {
    await api.sources.folders.update(src.id, { enabled: on })
    await queryClient.invalidateQueries({ queryKey: qk.folderSources })
  } catch (err) {
    notifyError(t('sources.folders.failed'), err)
  }
}

async function run(id: string) {
  try {
    const result = await api.sources.folders.run(id)
    if (result.status === 'error') notifyError(t('sources.folders.failed'), new Error(result.message))
    else notifySuccess(t('sources.folders.ran', { imported: result.imported }))
    await queryClient.invalidateQueries({ queryKey: qk.folderSources })
  } catch (err) {
    notifyError(t('sources.folders.failed'), err)
  }
}

async function remove(id: string) {
  try {
    await api.sources.folders.remove(id)
    notifySuccess(t('sources.folders.removed'))
    await queryClient.invalidateQueries({ queryKey: qk.folderSources })
  } catch (err) {
    notifyError(t('sources.folders.failed'), err)
  }
}

const selectClass = 'h-9 rounded-lg border border-input bg-background px-3 text-sm'
</script>

<template>
  <div class="flex flex-col gap-6" data-testid="folder-sources">
    <div class="flex flex-col gap-2">
      <p class="text-sm text-muted-foreground">{{ t('sources.folders.intro') }}</p>
      <p class="text-sm text-muted-foreground">{{ t('sources.folders.mount') }}</p>
    </div>

    <div class="flex justify-end">
      <Button data-testid="folder-add" @click="startAdd"><FolderOpen /> {{ t('sources.folders.add') }}</Button>
    </div>

    <EmptyState
      v-if="list.isSuccess.value && items.length === 0"
      :icon="FolderOpen"
      :title="t('sources.folders.empty')"
      :description="t('sources.folders.emptyBody')"
      class="rounded-xl border border-dashed border-border-strong"
    />

    <ul v-if="items.length" class="overflow-hidden rounded-xl border border-border bg-card">
      <li v-for="src in items" :key="src.id" class="flex flex-wrap items-center gap-3 border-b border-border px-4 py-3 last:border-0" :data-testid="`folder-${src.id}`">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span class="truncate text-sm font-medium">{{ src.name }}</span>
            <Badge v-if="src.builtin" variant="neutral">{{ t('sources.folders.builtin') }}</Badge>
          </div>
          <p class="truncate font-mono text-xs text-muted-foreground">{{ src.path }}</p>
          <p v-if="src.builtin" class="mt-1 text-xs text-muted-foreground">{{ t('sources.folders.builtinHint') }}</p>
          <p class="mt-1 text-xs text-muted-foreground">
            <template v-if="src.lastRun">{{ t('sources.folders.lastRun') }} {{ formatDateTime(src.lastRun.startedAt) }}</template>
            <template v-else>{{ t('sources.folders.never') }}</template>
            · {{ t('sources.folders.imported', { count: src.totalImported ?? 0 }) }}
            <span v-if="src.lastRun?.status === 'error'" class="text-destructive"> · {{ src.lastRun.message }}</span>
          </p>
          <SourceAccessFields kind="folder" :id="src.id" />
        </div>
        <Switch :model-value="src.enabled" :aria-label="t('sources.folders.enabled')" @update:model-value="toggle(src, $event)" />
        <Button variant="outline" size="sm" @click="run(src.id)"><RefreshCw /> {{ t('sources.folders.run') }}</Button>
        <Button variant="outline" size="sm" @click="startEdit(src)">{{ t('common.edit') }}</Button>
        <Button v-if="!src.builtin" variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="remove(src.id)"><Trash2 /></Button>
      </li>
    </ul>

    <Dialog v-model:open="open" :title="editing ? t('sources.folders.edit') : t('sources.folders.add')" :description="t('sources.folders.mount')" size="lg">
      <form class="flex flex-col gap-4" @submit.prevent="save">
        <div class="flex flex-col gap-1.5">
          <Label for="folder-name">{{ t('sources.folders.name') }}</Label>
          <Input id="folder-name" v-model="name" required maxlength="200" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="folder-path">{{ t('sources.folders.path') }}</Label>
          <div class="flex gap-2">
            <Input id="folder-path" v-model="path" :readonly="locked" required :placeholder="t('sources.folders.pathPlaceholder')" class="font-mono" data-testid="folder-path" />
            <Button type="button" variant="outline" :loading="checking" :disabled="locked" data-testid="folder-check" @click="check">{{ t('sources.folders.check') }}</Button>
          </div>
          <p v-if="locked" class="text-xs text-muted-foreground">{{ t('sources.folders.builtinHint') }}</p>
          <p v-if="checkNote" role="status" class="text-xs text-success">{{ checkNote }}</p>
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="flex flex-col gap-1.5">
            <Label for="folder-poll">{{ t('sources.folders.poll') }}</Label>
            <Input id="folder-poll" v-model="poll" inputmode="numeric" />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="folder-age">{{ t('sources.folders.minAge') }}</Label>
            <Input id="folder-age" v-model="minAge" inputmode="numeric" />
            <p class="text-xs text-muted-foreground">{{ t('sources.folders.minAgeHint') }}</p>
          </div>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="folder-post">{{ t('sources.folders.postAction') }}</Label>
          <select id="folder-post" v-model="post" :class="selectClass">
            <option value="keep">{{ t('sources.folders.postKeep') }}</option>
            <option value="move">{{ t('sources.folders.postMove') }}</option>
            <option value="delete">{{ t('sources.folders.postDelete') }}</option>
          </select>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="folder-pattern">{{ t('sources.folders.pattern') }} <span class="font-normal text-muted-foreground">({{ t('common.optional') }})</span></Label>
          <Input id="folder-pattern" v-model="pattern" placeholder="*.pdf" class="font-mono" />
          <p class="text-xs text-muted-foreground">{{ t('sources.folders.patternHint') }}</p>
        </div>
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="enabled" />
          {{ t('sources.folders.enabled') }}
        </label>
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="subdirs" />
          {{ t('sources.folders.subdirs') }}
        </label>
        <div>
          <p class="mb-2 text-sm font-medium">{{ t('sources.folders.dest') }}</p>
          <DestinationFields v-model="dest" id-prefix="folder-dest" />
        </div>
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="flex flex-col gap-1.5 text-sm">
            {{ t('access.sources.owner') }}
            <select v-model="ownerId" :class="selectClass">
              <option value="">{{ t('access.sources.noOwner') }}</option>
              <option v-for="u in users.data.value ?? []" :key="u.id" :value="u.id">{{ u.displayName || u.username }}</option>
            </select>
          </label>
          <label class="flex flex-col gap-1.5 text-sm">
            {{ t('access.sources.space') }}
            <select v-model="spaceId" :class="selectClass">
              <option value="">{{ t('access.sources.ownersPersonal') }}</option>
              <option v-for="s in spaces.data.value?.items ?? []" :key="s.id" :value="s.id">{{ spaceLabel(s, t) }}</option>
            </select>
          </label>
        </div>
        <div class="flex justify-end gap-2">
          <Button type="button" variant="subtle" @click="open = false">{{ t('common.cancel') }}</Button>
          <Button type="submit" :loading="busy">{{ t('common.save') }}</Button>
        </div>
      </form>
    </Dialog>
  </div>
</template>
