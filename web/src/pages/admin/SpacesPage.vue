<script setup lang="ts">
import { Home, Layers, Lock, Plus, Trash2, Users, X } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Space, SpaceRole } from '@/api'
import PageHeader from '@/components/common/PageHeader.vue'
import ColorPicker from '@/components/common/ColorPicker.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { spaceLabel } from '@/composables/useActiveSpace'
import { errorMessage, notifyError, notifySuccess } from '@/lib/notify'
import { useDirectory, useSpaceMutations, useSpaces } from '@/queries/access'

const { t } = useI18n()
const spaces = useSpaces(true)
const directory = useDirectory()
const m = useSpaceMutations()
const list = computed(() => spaces.data.value?.items ?? [])
const roles: SpaceRole[] = ['viewer', 'editor', 'manager']

function iconFor(s: Space) {
  return s.kind === 'personal' ? Lock : s.kind === 'household' ? Home : Users
}
const owner = (s: Space) => directory.data.value?.find((u) => u.id === s.ownerUserId)
function title(s: Space) {
  if (s.kind === 'personal') {
    const o = owner(s)
    return o ? `${t('access.spaces.personal')} · ${o.displayName || o.username}` : t('access.spaces.personal')
  }
  return spaceLabel(s, t)
}

// --- create ---
const createOpen = ref(false)
const form = ref({ name: '', asnPrefix: '', color: '#6366f1' })
const formError = ref('')
function startCreate() {
  form.value = { name: '', asnPrefix: '', color: '#6366f1' }
  formError.value = ''
  createOpen.value = true
}
async function submitCreate() {
  if (!form.value.name.trim()) {
    formError.value = t('access.spaces.nameRequired')
    return
  }
  try {
    await m.create.mutateAsync({ name: form.value.name.trim(), asnPrefix: form.value.asnPrefix.trim(), color: form.value.color })
    createOpen.value = false
    notifySuccess(t('access.spaces.created'))
  } catch (err) {
    formError.value = errorMessage(err)
  }
}

// --- edit ---
async function save(s: Space, patch: { name?: string; asnPrefix?: string }) {
  try {
    await m.update.mutateAsync({ id: s.id, ...patch })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
function onBlur(s: Space, field: 'name' | 'asnPrefix', e: Event) {
  const value = (e.target as HTMLInputElement).value.trim()
  if (value !== (s[field] ?? '') && (field !== 'name' || value)) void save(s, { [field]: value })
}

// --- members ---
const addUser = ref<Record<string, string>>({})
const candidates = (s: Space) => (directory.data.value ?? []).filter((u) => u.familyRole !== 'guest' && !s.members?.some((x) => x.userId === u.id))
async function addMember(s: Space) {
  const userId = addUser.value[s.id]
  if (!userId) return
  try {
    await m.setMember.mutateAsync({ id: s.id, userId, role: 'editor' })
    addUser.value[s.id] = ''
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
async function setRole(s: Space, userId: string, role: SpaceRole) {
  try {
    await m.setMember.mutateAsync({ id: s.id, userId, role })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
async function removeMember(s: Space, userId: string) {
  try {
    await m.removeMember.mutateAsync({ id: s.id, userId })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

// --- delete ---
const deleteTarget = ref<Space | null>(null)
const moveTo = ref('')
const deleteOpen = computed({
  get: () => !!deleteTarget.value,
  set: (v) => {
    if (!v) deleteTarget.value = null
  },
})
const moveOptions = computed(() => list.value.filter((s) => s.id !== deleteTarget.value?.id && s.kind !== 'personal'))
function startDelete(s: Space) {
  moveTo.value = list.value.find((x) => x.kind === 'household')?.id ?? ''
  deleteTarget.value = s
}
async function confirmDelete() {
  const s = deleteTarget.value
  if (!s) return
  try {
    await m.remove.mutateAsync({ id: s.id, moveTo: moveTo.value || undefined })
    deleteTarget.value = null
    notifySuccess(t('access.spaces.deleted'))
  } catch (err) {
    notifyError(t('toasts.deleteFailed'), err)
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-4xl px-4 py-6 md:px-8 md:py-8" data-testid="spaces-page">
    <PageHeader :title="t('access.spaces.title')" :subtitle="t('access.spaces.subtitle')">
      <Button data-testid="add-space" @click="startCreate"><Plus /> {{ t('access.spaces.add') }}</Button>
    </PageHeader>

    <div v-if="spaces.isPending.value" class="space-y-3"><Skeleton v-for="i in 3" :key="i" class="h-24 rounded-xl" /></div>
    <EmptyState v-else-if="!list.length" :icon="Layers" :title="t('access.spaces.emptyTitle')" :description="t('access.spaces.emptyBody')" />

    <ul v-else class="grid gap-4">
      <li v-for="s in list" :key="s.id" class="rounded-xl border border-border bg-card p-4 shadow-xs" :data-testid="`space-${s.kind}`">
        <div class="flex flex-wrap items-center gap-3">
          <span class="flex size-9 items-center justify-center rounded-lg bg-muted text-muted-foreground" :style="s.color ? { color: s.color } : undefined">
            <component :is="iconFor(s)" class="size-4.5" />
          </span>
          <div class="min-w-0 flex-1">
            <div v-if="s.kind === 'custom'" class="flex items-center gap-2">
              <Input
                :model-value="s.name"
                :aria-label="t('access.spaces.name')"
                class="h-8 max-w-xs font-medium"
                @blur="onBlur(s, 'name', $event)"
                @keydown.enter.prevent="($event.target as HTMLInputElement).blur()"
              />
            </div>
            <div v-else class="font-medium">{{ title(s) }}</div>
            <div class="mt-0.5 text-xs text-muted-foreground">
              {{ t('access.spaces.documents', { count: s.documentCount }) }}
              <template v-if="s.kind === 'household'"> · {{ t('access.spaces.householdHint') }}</template>
              <template v-else-if="s.kind === 'personal'"> · {{ t('access.spaces.personalHint') }}</template>
            </div>
          </div>
          <Badge :variant="s.kind === 'custom' ? 'accent' : 'neutral'">{{ t(`access.spaces.kind.${s.kind}`) }}</Badge>
          <div class="flex items-center gap-1.5 text-xs text-muted-foreground">
            <Label :for="`asn-${s.id}`" class="text-xs">{{ t('access.spaces.asnPrefix') }}</Label>
            <Input
              :id="`asn-${s.id}`"
              :model-value="s.asnPrefix"
              class="h-8 w-24 font-mono text-xs"
              placeholder="BIZ-"
              maxlength="12"
              @blur="onBlur(s, 'asnPrefix', $event)"
            />
          </div>
          <Button v-if="s.kind === 'custom'" variant="ghost" size="icon-sm" :aria-label="t('common.delete')" @click="startDelete(s)"><Trash2 /></Button>
        </div>

        <div v-if="s.kind === 'custom'" class="mt-4 border-t border-border pt-3">
          <h3 class="mb-2 text-xs font-medium text-muted-foreground">{{ t('access.spaces.members') }}</h3>
          <ul class="divide-y divide-border text-sm">
            <li v-for="mem in s.members ?? []" :key="mem.userId" class="flex items-center gap-3 py-1.5">
              <span class="min-w-0 flex-1 truncate">{{ mem.displayName || mem.username }}</span>
              <select
                :value="mem.role"
                :aria-label="t('access.spaces.roleFor', { name: mem.displayName || mem.username })"
                class="h-8 rounded-lg border border-input bg-background px-2 text-sm"
                @change="setRole(s, mem.userId, ($event.target as HTMLSelectElement).value as SpaceRole)"
              >
                <option v-for="r in roles" :key="r" :value="r">{{ t(`access.spaces.role.${r}`) }}</option>
              </select>
              <Button variant="ghost" size="icon-sm" :aria-label="t('access.spaces.removeMember')" @click="removeMember(s, mem.userId)"><X /></Button>
            </li>
            <li v-if="!(s.members ?? []).length" class="py-2 text-muted-foreground">{{ t('access.spaces.noMembers') }}</li>
          </ul>
          <div v-if="candidates(s).length" class="mt-2 flex items-center gap-2">
            <select
              v-model="addUser[s.id]"
              :aria-label="t('access.spaces.addMember')"
              class="h-8 min-w-0 flex-1 rounded-lg border border-input bg-background px-2 text-sm"
            >
              <option value="">{{ t('access.spaces.addMember') }}…</option>
              <option v-for="u in candidates(s)" :key="u.id" :value="u.id">{{ u.displayName || u.username }}</option>
            </select>
            <Button variant="outline" size="sm" :disabled="!addUser[s.id]" @click="addMember(s)">{{ t('access.add') }}</Button>
          </div>
        </div>
      </li>
    </ul>

    <Dialog v-model:open="createOpen" :title="t('access.spaces.add')" :description="t('access.spaces.addBody')" size="sm">
      <form id="space-form" class="grid gap-3" novalidate @submit.prevent="submitCreate">
        <div v-if="formError" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">{{ formError }}</div>
        <div class="grid gap-1.5">
          <Label for="space-name">{{ t('access.spaces.name') }}</Label>
          <Input id="space-name" v-model="form.name" placeholder="Business" autocomplete="off" />
        </div>
        <div class="grid gap-1.5">
          <Label for="space-asn">{{ t('access.spaces.asnPrefix') }} <span class="font-normal text-muted-foreground">({{ t('common.optional') }})</span></Label>
          <Input id="space-asn" v-model="form.asnPrefix" placeholder="BIZ-" maxlength="12" class="font-mono" />
          <p class="text-xs text-muted-foreground">{{ t('access.spaces.asnHint') }}</p>
        </div>
        <ColorPicker v-model="form.color" />
      </form>
      <template #footer>
        <Button variant="ghost" @click="createOpen = false">{{ t('common.cancel') }}</Button>
        <Button type="submit" form="space-form">{{ t('common.create') }}</Button>
      </template>
    </Dialog>

    <Dialog
      v-model:open="deleteOpen"
      :title="t('access.spaces.deleteTitle')"
      :description="t('access.spaces.deleteBody', { name: deleteTarget?.name ?? '' })"
      size="sm"
    >
      <div class="grid gap-1.5">
        <Label for="space-move">{{ t('access.spaces.moveTo') }}</Label>
        <select id="space-move" v-model="moveTo" class="h-9 rounded-lg border border-input bg-background px-3 text-sm">
          <option v-for="o in moveOptions" :key="o.id" :value="o.id">{{ spaceLabel(o, t) }}</option>
        </select>
      </div>
      <template #footer>
        <Button variant="ghost" @click="deleteOpen = false">{{ t('common.cancel') }}</Button>
        <Button variant="destructive" :disabled="!moveTo" @click="confirmDelete">{{ t('common.delete') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
