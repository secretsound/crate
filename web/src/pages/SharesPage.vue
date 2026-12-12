<script setup lang="ts">
import { Copy, ExternalLink, FileText, Folder, KeyRound, Link2, Trash2, Layers } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ShareLink } from '@/api'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDateTime } from '@/lib/format'
import { notify, notifyError } from '@/lib/notify'
import { shareUrl } from '@/lib/share'
import { useMe } from '@/queries'
import { useShareMutations, useShares } from '@/queries/access'

const { t, locale } = useI18n()
const me = useMe()
const isAdmin = computed(() => me.data.value?.role === 'admin')
const showAll = ref(false)
const shares = useShares(showAll)
const m = useShareMutations()
const list = computed(() => shares.data.value ?? [])

const variants = { active: 'success', expired: 'neutral', revoked: 'destructive', used_up: 'warning' } as const
const icons = { document: FileText, folder: Folder, selection: Layers } as const

function label(l: ShareLink) {
  return l.title || l.documentTitle || t(`access.shares.kind.${l.kind}`)
}

async function copy(l: ShareLink) {
  await navigator.clipboard.writeText(shareUrl(l.path))
  notify(t('toasts.copied'))
}

async function revoke(l: ShareLink) {
  try {
    await m.revoke.mutateAsync({ id: l.id })
    notify(t('access.shares.revoked'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

const removing = ref<ShareLink | null>(null)
const removeOpen = computed({
  get: () => !!removing.value,
  set: (v) => {
    if (!v) removing.value = null
  },
})
async function confirmRemove() {
  const l = removing.value
  removing.value = null
  if (!l) return
  try {
    await m.revoke.mutateAsync({ id: l.id, permanent: true })
  } catch (err) {
    notifyError(t('toasts.deleteFailed'), err)
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-5xl px-4 py-6 md:px-8 md:py-8" data-testid="shares-page">
    <PageHeader :title="t('access.shares.title')" :subtitle="t('access.shares.subtitle')">
      <label v-if="isAdmin" class="flex items-center gap-2 text-sm">
        <Checkbox :model-value="showAll" @update:model-value="showAll = $event === true" /> {{ t('access.shares.showAll') }}
      </label>
    </PageHeader>

    <div v-if="shares.isPending.value" class="space-y-2"><Skeleton v-for="i in 4" :key="i" class="h-14 rounded-xl" /></div>
    <EmptyState v-else-if="!list.length" :icon="Link2" :title="t('access.shares.emptyTitle')" :description="t('access.shares.emptyBody')" />

    <div v-else class="overflow-x-auto rounded-xl border border-border bg-card shadow-xs">
      <table class="w-full text-left text-sm">
        <thead class="text-xs text-muted-foreground">
          <tr class="border-b border-border">
            <th class="px-4 py-2.5 font-medium">{{ t('access.shares.link') }}</th>
            <th class="px-3 py-2.5 font-medium">{{ t('access.shares.statusLabel') }}</th>
            <th class="px-3 py-2.5 font-medium">{{ t('access.shares.viewsLabel') }}</th>
            <th class="px-3 py-2.5 font-medium max-md:hidden">{{ t('access.shares.lastViewed') }}</th>
            <th class="px-3 py-2.5 font-medium max-md:hidden">{{ t('access.shares.expires') }}</th>
            <th class="px-3 py-2.5"><span class="sr-only">{{ t('common.moreActions') }}</span></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="l in list" :key="l.id" class="border-b border-border last:border-0" :data-testid="`share-row-${l.id}`">
            <td class="px-4 py-2.5">
              <div class="flex min-w-0 items-center gap-3">
                <component :is="icons[l.kind]" class="size-4 shrink-0 text-muted-foreground" />
                <div class="min-w-0">
                  <RouterLink v-if="l.documentId" :to="`/documents/${l.documentId}`" class="block truncate font-medium hover:underline">{{ label(l) }}</RouterLink>
                  <div v-else class="truncate font-medium">{{ label(l) }}</div>
                  <div class="flex items-center gap-2 text-xs text-muted-foreground">
                    <span v-if="l.kind === 'selection'">{{ t('access.shares.items', { count: l.itemCount }) }}</span>
                    <span v-if="l.createdByName">{{ l.createdByName }}</span>
                    <KeyRound v-if="l.hasPassword" class="size-3" :aria-label="t('access.share.passwordProtected')" />
                    <span v-if="!l.allowDownload">{{ t('access.shares.viewOnly') }}</span>
                  </div>
                </div>
              </div>
            </td>
            <td class="px-3 py-2.5"><Badge :variant="variants[l.status]">{{ t(`access.shares.status.${l.status}`) }}</Badge></td>
            <td class="px-3 py-2.5 tabular">{{ l.viewCount }}<span v-if="l.maxViews" class="text-muted-foreground"> / {{ l.maxViews }}</span></td>
            <td class="px-3 py-2.5 text-xs text-muted-foreground max-md:hidden">{{ l.lastViewedAt ? formatDateTime(l.lastViewedAt, locale) : '—' }}</td>
            <td class="px-3 py-2.5 text-xs text-muted-foreground max-md:hidden">
              <span v-if="l.expiresAt">{{ formatDateTime(l.expiresAt, locale) }}</span>
              <span v-else class="text-warning">{{ t('access.share.neverExpires') }}</span>
            </td>
            <td class="px-3 py-2.5">
              <div class="flex items-center justify-end gap-1">
                <Button variant="ghost" size="icon-sm" :aria-label="t('access.share.copy')" @click="copy(l)"><Copy /></Button>
                <Button variant="ghost" size="icon-sm" as="a" :href="l.path" target="_blank" rel="noopener" :aria-label="t('actions.open')"><ExternalLink /></Button>
                <Button v-if="l.status === 'active'" variant="outline" size="sm" :data-testid="`revoke-${l.id}`" @click="revoke(l)">{{ t('access.shares.revoke') }}</Button>
                <Button v-else variant="ghost" size="icon-sm" :aria-label="t('common.delete')" @click="removing = l"><Trash2 /></Button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <Dialog v-model:open="removeOpen" :title="t('access.shares.deleteTitle')" :description="t('access.shares.deleteBody')" size="sm">
      <template #footer>
        <Button variant="ghost" @click="removeOpen = false">{{ t('common.cancel') }}</Button>
        <Button variant="destructive" @click="confirmRemove">{{ t('common.delete') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
