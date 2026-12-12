<script setup lang="ts">
import { Check, Copy, Link2, ShieldAlert } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ApiError, type CreateShare, type ShareLink } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { requestReauth } from '@/lib/reauth'
import { errorMessage, notify } from '@/lib/notify'
import { useDocumentShares, useShareMutations } from '@/queries/access'
import { useAccessUi } from '@/stores/access'
import { formatDate } from '@/lib/format'
import { shareUrl } from '@/lib/share'

const { t, locale } = useI18n()
const ui = useAccessUi()
const m = useShareMutations()

const open = ref(false)
const expiresIn = ref<CreateShare['expiresIn']>('7d')
const customDate = ref('')
const password = ref('')
const allowDownload = ref(true)
const maxViews = ref<number | null>(null)
const confirmSensitive = ref(false)
const needsConfirm = ref(false)
const error = ref('')
const created = ref<ShareLink | null>(null)
const copied = ref(false)

const target = computed(() => ui.shareRequest)
const docId = computed(() => (target.value?.kind === 'document' ? target.value.documentId : undefined))
const existing = useDocumentShares(docId)

watch(
  () => ui.shareRequest,
  (req) => {
    if (!req) return
    expiresIn.value = '7d'
    customDate.value = ''
    password.value = ''
    allowDownload.value = true
    maxViews.value = null
    confirmSensitive.value = false
    needsConfirm.value = req.kind === 'document' && !!req.sensitivity && req.sensitivity !== 'normal'
    error.value = ''
    created.value = null
    copied.value = false
    open.value = true
  },
)
watch(open, (o) => {
  if (!o) ui.shareRequest = null
})

const expiries: CreateShare['expiresIn'][] = ['1h', '1d', '7d', '30d', 'custom', 'never']
const minDate = computed(() => new Date(Date.now() + 60_000).toISOString().slice(0, 16))
const title = computed(() => {
  const k = target.value?.kind
  return k === 'folder' ? t('access.share.titleFolder') : k === 'selection' ? t('access.share.titleSelection') : t('access.share.titleDocument')
})

function body(): CreateShare | null {
  const tg = target.value
  if (!tg) return null
  const b: CreateShare = {
    kind: tg.kind,
    expiresIn: expiresIn.value,
    allowDownload: allowDownload.value,
    password: password.value || undefined,
    maxViews: maxViews.value && maxViews.value > 0 ? maxViews.value : undefined,
    confirmSensitive: confirmSensitive.value || undefined,
  }
  if (tg.kind === 'document') b.documentId = tg.documentId
  if (tg.kind === 'folder') b.folderId = tg.folderId
  if (tg.kind === 'selection') b.documentIds = tg.documentIds
  if (expiresIn.value === 'custom') b.expiresAt = new Date(customDate.value).toISOString()
  return b
}

const busy = ref(false)
async function submit() {
  const b = body()
  if (!b) return
  if (expiresIn.value === 'custom' && (!customDate.value || Number.isNaN(new Date(customDate.value).getTime()))) {
    error.value = t('access.share.customRequired')
    return
  }
  if (needsConfirm.value && !confirmSensitive.value) {
    error.value = t('access.share.confirmRequired')
    return
  }
  busy.value = true
  error.value = ''
  try {
    created.value = await create(b)
  } catch (err) {
    if (err instanceof ApiError && err.code === 'confirm_sensitive') {
      needsConfirm.value = true
      error.value = t('access.share.confirmRequired')
    } else {
      error.value = errorMessage(err)
    }
  } finally {
    busy.value = false
  }
}

async function create(b: CreateShare): Promise<ShareLink> {
  try {
    return await m.create.mutateAsync(b)
  } catch (err) {
    if (err instanceof ApiError && err.code === 'reauth_required' && (await requestReauth())) return m.create.mutateAsync(b)
    throw err
  }
}

const url = computed(() => (created.value ? shareUrl(created.value.path) : ''))
async function copy(text: string) {
  await navigator.clipboard.writeText(text)
  copied.value = true
  notify(t('toasts.copied'))
}
async function revoke(l: ShareLink) {
  await m.revoke.mutateAsync({ id: l.id })
}
</script>

<template>
  <Dialog v-model:open="open" :title="title" :description="t('access.share.body')" size="md">
    <div v-if="created" class="grid gap-3" data-testid="share-created">
      <p class="text-sm text-muted-foreground">{{ t('access.share.ready') }}</p>
      <div class="flex items-center gap-2">
        <Input :model-value="url" readonly class="font-mono text-xs" aria-label="URL" data-testid="share-url" @focus="($event.target as HTMLInputElement).select()" />
        <Button variant="outline" @click="copy(url)"><component :is="copied ? Check : Copy" /> {{ t('access.share.copy') }}</Button>
      </div>
      <p class="text-xs text-muted-foreground">
        {{ created.expiresAt ? t('access.share.expiresOn', { date: formatDate(created.expiresAt, locale) }) : t('access.share.neverExpires') }}
        <template v-if="created.hasPassword"> · {{ t('access.share.passwordProtected') }}</template>
        <template v-if="created.maxViews"> · {{ t('access.share.maxViewsN', { count: created.maxViews }) }}</template>
      </p>
    </div>

    <form v-else id="share-form" class="grid gap-4" novalidate @submit.prevent="submit">
      <div v-if="error" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">{{ error }}</div>

      <div v-if="needsConfirm" class="flex items-start gap-3 rounded-lg border border-warning/40 bg-warning-soft px-3 py-2.5 text-sm" data-testid="share-sensitive">
        <ShieldAlert class="mt-0.5 size-4 shrink-0 text-warning" />
        <label class="flex flex-1 items-start gap-2">
          <Checkbox :model-value="confirmSensitive" @update:model-value="confirmSensitive = $event === true" />
          <span>{{ t('access.share.confirmSensitive') }}</span>
        </label>
      </div>

      <div class="grid gap-1.5">
        <Label for="share-expiry">{{ t('access.share.expiry') }}</Label>
        <select id="share-expiry" v-model="expiresIn" class="h-9 rounded-lg border border-input bg-background px-3 text-sm" data-testid="share-expiry">
          <option v-for="e in expiries" :key="e" :value="e">{{ t(`access.share.expiries.${e}`) }}</option>
        </select>
        <Input v-if="expiresIn === 'custom'" v-model="customDate" type="datetime-local" :min="minDate" aria-label="Expires at" />
        <p v-if="expiresIn === 'never'" class="flex items-center gap-1.5 text-xs text-warning">
          <ShieldAlert class="size-3.5" /> {{ t('access.share.neverWarning') }}
        </p>
      </div>

      <div class="grid gap-1.5">
        <Label for="share-password">{{ t('access.share.password') }} <span class="font-normal text-muted-foreground">({{ t('common.optional') }})</span></Label>
        <Input id="share-password" v-model="password" type="password" autocomplete="new-password" data-testid="share-password" />
      </div>

      <div class="grid grid-cols-2 gap-4">
        <div class="grid gap-1.5">
          <Label for="share-views">{{ t('access.share.maxViews') }}</Label>
          <Input id="share-views" v-model.number="maxViews" type="number" min="1" max="100000" :placeholder="t('access.share.unlimited')" />
        </div>
        <div class="flex items-end justify-between gap-2 pb-1.5">
          <Label for="share-download">{{ t('access.share.allowDownload') }}</Label>
          <Switch id="share-download" v-model="allowDownload" />
        </div>
      </div>

      <div v-if="docId && existing.data.value?.length" class="border-t border-border pt-3">
        <h3 class="mb-1.5 text-xs font-medium text-muted-foreground">{{ t('access.share.existing') }}</h3>
        <ul class="grid gap-1.5 text-sm">
          <li v-for="l in existing.data.value" :key="l.id" class="flex items-center gap-2">
            <Link2 class="size-3.5 shrink-0 text-muted-foreground" />
            <span class="min-w-0 flex-1 truncate text-xs text-muted-foreground">{{ t('access.shares.views', { count: l.viewCount }) }}</span>
            <Badge :variant="l.status === 'active' ? 'success' : 'neutral'">{{ t(`access.shares.status.${l.status}`) }}</Badge>
            <Button variant="ghost" size="sm" @click="copy(shareUrl(l.path))">{{ t('access.share.copy') }}</Button>
            <Button v-if="l.status === 'active'" variant="ghost" size="sm" @click="revoke(l)">{{ t('access.shares.revoke') }}</Button>
          </li>
        </ul>
      </div>
    </form>

    <template #footer>
      <Button variant="ghost" @click="open = false">{{ created ? t('common.done') : t('common.cancel') }}</Button>
      <Button v-if="!created" type="submit" form="share-form" :loading="busy" data-testid="share-create"><Link2 /> {{ t('access.share.create') }}</Button>
    </template>
  </Dialog>
</template>
