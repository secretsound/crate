<script setup lang="ts">
import { Check, Copy, FileText, Folder, History, MailPlus, Tag, UserRoundCheck, X } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { Guest, GuestLinkResult } from '@/api'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDate, formatDateTime } from '@/lib/format'
import { errorMessage, notify, notifyError } from '@/lib/notify'
import { useFolders, useTags } from '@/queries'
import { useGuestMutations, useGuestReceipts, useGuests } from '@/queries/access'
import { refDebounced } from '@vueuse/core'
import { useQuery } from '@tanstack/vue-query'

const { t, locale } = useI18n()
const guests = useGuests()
const m = useGuestMutations()
const folders = useFolders()
const tags = useTags()
const list = computed(() => guests.data.value ?? [])
const variants = { active: 'success', expired: 'neutral', revoked: 'destructive' } as const
const grantIcons = { folder: Folder, tag: Tag, document: FileText } as const

// --- invite ---
const inviteOpen = ref(false)
const form = ref({ email: '', name: '', note: '', days: 14, sendEmail: true })
const pickedFolders = ref<string[]>([])
const pickedTags = ref<string[]>([])
const pickedDocs = ref<{ id: string; title: string }[]>([])
const docQuery = ref('')
const debounced = refDebounced(docQuery, 250)
const docHits = useQuery({
  queryKey: computed(() => ['guest-doc-search', debounced.value]),
  queryFn: () => api.search.query({ q: debounced.value, limit: 6 }),
  enabled: () => debounced.value.trim().length > 1,
  select: (r) => r.items.map((h) => ({ id: h.document.id, title: h.document.title })),
})
const error = ref('')
const result = ref<GuestLinkResult | null>(null)
const copied = ref(false)
const days = [1, 7, 14, 30, 90]

function startInvite() {
  form.value = { email: '', name: '', note: '', days: 14, sendEmail: true }
  pickedFolders.value = []
  pickedTags.value = []
  pickedDocs.value = []
  docQuery.value = ''
  error.value = ''
  result.value = null
  copied.value = false
  inviteOpen.value = true
}

function toggle(list: { value: string[] }, id: string) {
  list.value = list.value.includes(id) ? list.value.filter((x) => x !== id) : [...list.value, id]
}

const grantCount = computed(() => pickedFolders.value.length + pickedTags.value.length + pickedDocs.value.length)

async function submitInvite() {
  if (!form.value.email.includes('@')) {
    error.value = t('access.guests.emailRequired')
    return
  }
  if (!grantCount.value) {
    error.value = t('access.guests.grantRequired')
    return
  }
  error.value = ''
  try {
    result.value = await m.invite.mutateAsync({
      email: form.value.email.trim(),
      name: form.value.name.trim() || undefined,
      note: form.value.note.trim() || undefined,
      days: form.value.days,
      sendEmail: form.value.sendEmail,
      grants: [
        ...pickedFolders.value.map((targetId) => ({ kind: 'folder' as const, targetId })),
        ...pickedTags.value.map((targetId) => ({ kind: 'tag' as const, targetId })),
        ...pickedDocs.value.map((d) => ({ kind: 'document' as const, targetId: d.id })),
      ],
    })
  } catch (err) {
    error.value = errorMessage(err)
  }
}

const linkText = (r: GuestLinkResult) => r.url || new URL(r.path, window.location.origin).toString()
async function copy(text: string) {
  await navigator.clipboard.writeText(text)
  copied.value = true
  notify(t('toasts.copied'))
}

// --- row actions ---
const linkFor = ref<GuestLinkResult | null>(null)
const linkOpen = computed({
  get: () => !!linkFor.value,
  set: (v) => {
    if (!v) linkFor.value = null
  },
})
async function newLink(g: Guest) {
  try {
    linkFor.value = await m.newLink.mutateAsync({ id: g.userId })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
async function extend(g: Guest, addDays: number) {
  const base = g.status === 'active' ? new Date(g.accessExpiresAt) : new Date()
  base.setDate(base.getDate() + addDays)
  try {
    await m.extend.mutateAsync({ id: g.userId, expiresAt: base.toISOString() })
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
const revoking = ref<Guest | null>(null)
const revokeOpen = computed({
  get: () => !!revoking.value,
  set: (v) => {
    if (!v) revoking.value = null
  },
})
async function confirmRevoke() {
  const g = revoking.value
  revoking.value = null
  if (!g) return
  try {
    await m.revoke.mutateAsync(g.userId)
    notify(t('access.guests.revoked'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

// --- receipts ---
const receiptsFor = ref<Guest | null>(null)
const receiptsOpen = computed({
  get: () => !!receiptsFor.value,
  set: (v) => {
    if (!v) receiptsFor.value = null
  },
})
const receipts = useGuestReceipts(() => receiptsFor.value?.userId)
watch(receiptsOpen, () => {})
const grantLabel = (g: { targetName?: string; targetId: string; kind: string }) => g.targetName || g.targetId.slice(0, 8)
</script>

<template>
  <div class="mx-auto w-full max-w-5xl px-4 py-6 md:px-8 md:py-8" data-testid="guests-page">
    <PageHeader :title="t('access.guests.title')" :subtitle="t('access.guests.subtitle')">
      <Button data-testid="invite-guest" @click="startInvite"><MailPlus /> {{ t('access.guests.invite') }}</Button>
    </PageHeader>

    <div v-if="guests.isPending.value" class="space-y-2"><Skeleton v-for="i in 3" :key="i" class="h-20 rounded-xl" /></div>
    <EmptyState v-else-if="!list.length" :icon="UserRoundCheck" :title="t('access.guests.emptyTitle')" :description="t('access.guests.emptyBody')" />

    <ul v-else class="grid gap-3">
      <li v-for="g in list" :key="g.userId" class="rounded-xl border border-border bg-card p-4 shadow-xs" :data-testid="`guest-${g.email}`">
        <div class="flex flex-wrap items-start gap-3">
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2">
              <span class="truncate font-medium">{{ g.name || g.email }}</span>
              <Badge :variant="variants[g.status]">{{ t(`access.guests.status.${g.status}`) }}</Badge>
            </div>
            <div class="truncate text-xs text-muted-foreground">{{ g.email }}<template v-if="g.note"> · {{ g.note }}</template></div>
            <div class="mt-2 flex flex-wrap gap-1.5">
              <Badge v-for="(gr, i) in g.grants" :key="i" variant="outline"><component :is="grantIcons[gr.kind]" /> {{ grantLabel(gr) }}</Badge>
            </div>
          </div>
          <div class="text-right text-xs text-muted-foreground">
            <div>{{ t('access.guests.until', { date: formatDate(g.accessExpiresAt, locale) }) }}</div>
            <div>{{ g.receiptCount ? t('access.guests.opens', { count: g.receiptCount }) : t('access.guests.noOpens') }}</div>
            <div v-if="g.lastAccessedAt">{{ formatDateTime(g.lastAccessedAt, locale) }}</div>
          </div>
        </div>
        <div class="mt-3 flex flex-wrap items-center gap-2 border-t border-border pt-3">
          <Button variant="outline" size="sm" :data-testid="`receipts-${g.email}`" @click="receiptsFor = g"><History /> {{ t('access.guests.receipts') }}</Button>
          <Button v-if="g.status === 'active'" variant="outline" size="sm" @click="newLink(g)"><MailPlus /> {{ t('access.guests.newLink') }}</Button>
          <Button v-if="g.status !== 'revoked'" variant="ghost" size="sm" @click="extend(g, 7)">{{ t('access.guests.extend', { days: 7 }) }}</Button>
          <Button v-if="g.status === 'active'" variant="ghost" size="sm" class="ml-auto text-destructive" :data-testid="`revoke-${g.email}`" @click="revoking = g">
            <X /> {{ t('access.guests.revoke') }}
          </Button>
        </div>
      </li>
    </ul>

    <Dialog v-model:open="inviteOpen" :title="t('access.guests.invite')" :description="t('access.guests.inviteBody')" size="lg">
      <div v-if="result" class="grid gap-3" data-testid="guest-link-result">
        <p class="text-sm">{{ result.emailed ? t('access.guests.emailed', { email: form.email }) : t('access.guests.copyLink') }}</p>
        <div class="flex items-center gap-2">
          <Input :model-value="linkText(result)" readonly class="font-mono text-xs" aria-label="Link" @focus="($event.target as HTMLInputElement).select()" />
          <Button variant="outline" @click="copy(linkText(result))"><component :is="copied ? Check : Copy" /> {{ t('access.share.copy') }}</Button>
        </div>
        <p class="text-xs text-muted-foreground">{{ t('access.guests.linkOnce', { date: formatDateTime(result.linkExpiresAt, locale) }) }}</p>
      </div>
      <form v-else id="guest-form" class="grid gap-4" novalidate @submit.prevent="submitInvite">
        <div v-if="error" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">{{ error }}</div>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="grid gap-1.5">
            <Label for="guest-email">{{ t('setup.email') }}</Label>
            <Input id="guest-email" v-model="form.email" type="email" autocomplete="off" placeholder="accountant@example.com" />
          </div>
          <div class="grid gap-1.5">
            <Label for="guest-name">{{ t('setup.displayName') }}</Label>
            <Input id="guest-name" v-model="form.name" autocomplete="off" />
          </div>
          <div class="grid gap-1.5">
            <Label for="guest-days">{{ t('access.guests.duration') }}</Label>
            <select id="guest-days" v-model.number="form.days" class="h-9 rounded-lg border border-input bg-background px-3 text-sm">
              <option v-for="d in days" :key="d" :value="d">{{ t('access.guests.days', { count: d }) }}</option>
            </select>
          </div>
          <div class="grid gap-1.5">
            <Label for="guest-note">{{ t('access.guests.note') }}</Label>
            <Input id="guest-note" v-model="form.note" placeholder="Accountant, tax year 2025" />
          </div>
        </div>

        <fieldset class="grid gap-3 rounded-lg border border-border p-3">
          <legend class="px-1 text-xs font-medium text-muted-foreground">{{ t('access.guests.scope') }}</legend>
          <div v-if="folders.data.value?.length">
            <div class="mb-1 text-xs text-muted-foreground">{{ t('nav.folders') }}</div>
            <div class="flex flex-wrap gap-x-4 gap-y-1">
              <label v-for="f in folders.data.value" :key="f.id" class="flex items-center gap-1.5 text-sm">
                <Checkbox :model-value="pickedFolders.includes(f.id)" @update:model-value="toggle(pickedFolders as never, f.id)" /> {{ f.name }}
              </label>
            </div>
          </div>
          <div v-if="tags.data.value?.length">
            <div class="mb-1 text-xs text-muted-foreground">{{ t('nav.tags') }}</div>
            <div class="flex flex-wrap gap-x-4 gap-y-1">
              <label v-for="tg in tags.data.value" :key="tg.id" class="flex items-center gap-1.5 text-sm">
                <Checkbox :model-value="pickedTags.includes(tg.id)" @update:model-value="toggle(pickedTags as never, tg.id)" /> {{ tg.name }}
              </label>
            </div>
          </div>
          <div>
            <div class="mb-1 text-xs text-muted-foreground">{{ t('access.guests.documents') }}</div>
            <div class="mb-1.5 flex flex-wrap gap-1.5">
              <Badge v-for="d in pickedDocs" :key="d.id" variant="accent">
                {{ d.title }}
                <button type="button" :aria-label="t('common.clear')" @click="pickedDocs = pickedDocs.filter((x) => x.id !== d.id)"><X /></button>
              </Badge>
            </div>
            <Input v-model="docQuery" :placeholder="t('access.guests.searchDocuments')" />
            <ul v-if="docHits.data.value?.length" class="mt-1 overflow-hidden rounded-lg border border-border text-sm">
              <li v-for="h in docHits.data.value" :key="h.id">
                <button
                  type="button"
                  class="w-full truncate px-3 py-1.5 text-left hover:bg-hover"
                  @click="pickedDocs.some((x) => x.id === h.id) || pickedDocs.push(h); docQuery = ''"
                >
                  {{ h.title }}
                </button>
              </li>
            </ul>
          </div>
        </fieldset>

        <label class="flex items-center gap-2 text-sm">
          <Checkbox :model-value="form.sendEmail" @update:model-value="form.sendEmail = $event === true" /> {{ t('access.guests.sendEmail') }}
        </label>
      </form>
      <template #footer>
        <Button variant="ghost" @click="inviteOpen = false">{{ result ? t('common.done') : t('common.cancel') }}</Button>
        <Button v-if="!result" type="submit" form="guest-form" :loading="m.invite.isPending.value" data-testid="send-invite">{{ t('access.guests.sendInvite') }}</Button>
      </template>
    </Dialog>

    <Dialog v-model:open="linkOpen" :title="t('access.guests.newLink')" size="md">
      <div v-if="linkFor" class="grid gap-3">
        <div class="flex items-center gap-2">
          <Input :model-value="linkText(linkFor)" readonly class="font-mono text-xs" aria-label="Link" />
          <Button variant="outline" @click="copy(linkText(linkFor))"><Copy /> {{ t('access.share.copy') }}</Button>
        </div>
        <p class="text-xs text-muted-foreground">{{ t('access.guests.linkOnce', { date: formatDateTime(linkFor.linkExpiresAt, locale) }) }}</p>
      </div>
    </Dialog>

    <Dialog v-model:open="revokeOpen" :title="t('access.guests.revoke')" :description="t('access.guests.revokeBody', { name: revoking?.name || revoking?.email || '' })" size="sm">
      <template #footer>
        <Button variant="ghost" @click="revokeOpen = false">{{ t('common.cancel') }}</Button>
        <Button variant="destructive" @click="confirmRevoke">{{ t('access.guests.revoke') }}</Button>
      </template>
    </Dialog>

    <Dialog v-model:open="receiptsOpen" :title="t('access.guests.receiptsTitle', { name: receiptsFor?.name || receiptsFor?.email || '' })" size="lg">
      <div v-if="receipts.isPending.value" class="space-y-2"><Skeleton v-for="i in 3" :key="i" class="h-8" /></div>
      <p v-else-if="!receipts.data.value?.length" class="py-4 text-sm text-muted-foreground">{{ t('access.guests.noOpens') }}</p>
      <table v-else class="w-full text-left text-sm" data-testid="receipts-table">
        <thead class="text-xs text-muted-foreground">
          <tr class="border-b border-border">
            <th class="py-2 pr-3 font-medium">{{ t('access.audit.time') }}</th>
            <th class="py-2 pr-3 font-medium">{{ t('access.audit.action') }}</th>
            <th class="py-2 pr-3 font-medium">{{ t('access.audit.document') }}</th>
            <th class="py-2 font-medium max-sm:hidden">IP</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in receipts.data.value" :key="r.id" class="border-b border-border last:border-0">
            <td class="py-2 pr-3 text-xs tabular">{{ formatDateTime(r.createdAt, locale) }}</td>
            <td class="py-2 pr-3"><Badge variant="neutral">{{ r.action }}</Badge></td>
            <td class="py-2 pr-3">{{ r.documentTitle }}</td>
            <td class="py-2 font-mono text-xs text-muted-foreground max-sm:hidden">{{ r.ip }}</td>
          </tr>
        </tbody>
      </table>
    </Dialog>
  </div>
</template>
