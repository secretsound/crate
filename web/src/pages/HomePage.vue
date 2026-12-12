<script setup lang="ts">
import { ArrowRight, Check, FileText, HardDrive, Inbox, Link2, Loader, Mail, PinOff, Shield, Smartphone, Sprout, Upload, FolderPlus, X } from '@lucide/vue'
import { computed, ref, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Button from '@/components/ui/Button.vue'
import Badge from '@/components/ui/Badge.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Tip from '@/components/ui/Tip.vue'
import HomeGapsCard from '@/components/smart/HomeGapsCard.vue'
import HomeWarnings from '@/components/system/HomeWarnings.vue'
import { useSystemHealth } from '@/queries/reliability'
import HomeYearCard from '@/components/smart/HomeYearCard.vue'
import StarterPackDialog from '@/components/smart/StarterPackDialog.vue'
import { useStarterPacks } from '@/queries/smart'
import DocumentCard from '@/components/documents/DocumentCard.vue'
import { useDocLookups } from '@/components/documents/useDocLookups'
import { useDocumentList, useMe, useSavedViews, useSourcesStatus, useStats } from '@/queries'
import { formatBytes, formatNumber } from '@/lib/format'
import { usePreferences } from '@/stores/preferences'
import { useUi } from '@/stores/ui'
import { installPrompt, isStandalone, promptInstall } from '@/pwa'
import { notify } from '@/lib/notify'
import { updateSavedView } from '@/composables/useSavedViewActions'
import { cn } from '@/lib/utils'

const { t, locale } = useI18n()
const router = useRouter()
const me = useMe()
const isAdmin = computed(() => me.data.value?.role === 'admin')
const sourceStatus = useSourcesStatus(isAdmin)
const stats = useStats()
const health = useSystemHealth(isAdmin)
const prefs = usePreferences()
const packsOpen = ref(false)
const packs = useStarterPacks(isAdmin)
const ui = useUi()
const look = useDocLookups()
const recent = useDocumentList(() => ({ sort: '-createdAt', limit: 12 }))
const saved = useSavedViews()
const pinned = computed(() => (saved.data.value ?? []).filter((v) => v.pinToDashboard))
const reviewCount = computed(() => stats.data.value?.needsReview ?? stats.data.value?.inbox ?? 0)
const recentDocs = computed(() => recent.data.value?.pages[0]?.items.slice(0, 12) ?? [])

const greeting = computed(() => {
  const h = new Date().getHours()
  const key = h < 12 ? 'home.morning' : h < 18 ? 'home.afternoon' : 'home.evening'
  const name = (me.data.value?.displayName || me.data.value?.username || '').split(' ')[0]
  return t(key, { name })
})

const statCards = computed(() => {
  const s = stats.data.value
  return [
    { label: t('home.statDocuments'), value: s ? formatNumber(s.documents, locale.value) : '', icon: FileText, to: '/documents' },
    { label: t('home.statInbox'), value: s ? formatNumber(s.needsReview ?? s.inbox, locale.value) : '', icon: Inbox, to: '/inbox' },
    { label: t('home.statProcessing'), value: s ? formatNumber(s.processing, locale.value) : '', icon: Loader, to: '/documents?view=list' },
    { label: t('home.statStorage'), value: s ? formatBytes(s.storageBytes, locale.value) : '', icon: HardDrive, to: '/settings' },
  ]
})

const installDone = computed(() => isStandalone.value || prefs.installDismissed)

interface CheckItem {
  id: string
  icon: Component
  title: string
  hint: string
  done: boolean
  soon?: boolean
  action?: () => void
}

const checklist = computed<CheckItem[]>(() => {
  const s = stats.data.value
  return [
    { id: 'upload', icon: Upload, title: t('home.checkUpload'), hint: t('home.checkUploadHint'), done: !!s && s.documents > 0, action: () => ui.openFilePicker() },
    { id: 'folder', icon: FolderPlus, title: t('home.checkFolder'), hint: t('home.checkFolderHint'), done: !!s && s.folders > 0, action: () => ui.requestNewFolder(null) },
    { id: 'install', icon: Smartphone, title: t('home.checkInstall'), hint: t('home.checkInstallHint'), done: installDone.value, action: install },
    { id: 'email', icon: Mail, title: t('home.checkEmail'), hint: t('home.checkEmailHint'), done: (sourceStatus.data.value?.email.accounts ?? 0) > 0, action: () => router.push('/settings/sources?tab=email') },
    { id: 'request', icon: Link2, title: t('home.checkRequest'), hint: t('home.checkRequestHint'), done: (sourceStatus.data.value?.fileRequests.active ?? 0) > 0, action: () => router.push('/settings/sources?tab=requests') },
    ...(isAdmin.value
      ? [{ id: 'starter', icon: Sprout, title: t('smart.packs.checkTitle'), hint: t('smart.packs.checkHint'), done: (packs.data.value?.applied.length ?? 0) > 0, action: () => (packsOpen.value = true) }]
      : []),
    ...(isAdmin.value
      ? [{ id: 'backup', icon: Shield, title: t('home.checkBackup'), hint: t('home.checkBackupHint'), done: !!health.data.value?.backup?.lastSuccess, action: () => router.push('/admin/data') }]
      : []),
  ]
})
const actionable = computed(() => checklist.value.filter((c) => !c.soon))
const doneCount = computed(() => actionable.value.filter((c) => c.done).length)
const showChecklist = computed(() => !prefs.checklistDismissed && stats.isSuccess.value)

async function install() {
  if (installPrompt.value) {
    if (await promptInstall()) prefs.installDismissed = true
  } else {
    notify(t('home.checkInstallManual'))
    prefs.installDismissed = true
  }
}

const isEmpty = computed(() => stats.isSuccess.value && stats.data.value?.documents === 0)
</script>

<template>
  <div class="mx-auto w-full max-w-6xl px-4 py-6 md:px-8 md:py-8">
    <header class="mb-6">
      <h1 class="text-2xl font-semibold tracking-tight">
        <template v-if="me.data.value">{{ greeting }}</template>
        <Skeleton v-else class="h-8 w-64" />
      </h1>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('home.subtitle') }}</p>
    </header>

    <HomeWarnings v-if="isAdmin" />

    <section class="mb-8 grid grid-cols-2 gap-3 lg:grid-cols-4" :aria-label="t('home.subtitle')">
      <RouterLink
        v-for="card in statCards"
        :key="card.label"
        :to="card.to"
        class="group rounded-xl border border-border bg-card p-4 shadow-xs outline-none transition-[border-color,box-shadow] hover:border-border-strong hover:shadow-sm focus-visible:ring-2 focus-visible:ring-ring"
      >
        <div class="flex items-center justify-between text-muted-foreground">
          <span class="text-[13px] font-medium">{{ card.label }}</span>
          <component :is="card.icon" class="size-4" />
        </div>
        <div class="mt-2 text-2xl font-semibold tracking-tight tabular">
          <Skeleton v-if="stats.isPending.value" class="h-8 w-16" />
          <template v-else>{{ card.value }}</template>
        </div>
      </RouterLink>
    </section>

    <section v-if="pinned.length" class="mb-8" :aria-label="t('home.smartFolders')">
      <h2 class="mb-3 text-[15px] font-semibold tracking-tight">{{ t('home.smartFolders') }}</h2>
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <RouterLink
          v-for="view in pinned"
          :key="view.id"
          :to="view.query ? `/documents?${view.query.replace(/^\?/, '')}` : '/documents'"
          class="relative rounded-xl border border-border bg-card p-4 pr-10 shadow-xs hover:border-border-strong"
        >
          <button
            type="button"
            class="absolute top-2 right-2 inline-flex size-8 items-center justify-center rounded-md text-muted-foreground hover:bg-hover hover:text-foreground"
            :aria-label="t('views.unpin')"
            @click.stop.prevent="updateSavedView(view.id, { pinToDashboard: false })"
          >
            <PinOff class="size-3.5" />
          </button>
          <div class="truncate text-sm font-medium">{{ view.name }}</div>
          <div v-if="view.count != null" class="mt-1 text-xs text-muted-foreground tabular">
            {{ t('common.documentsCount', { count: view.count }, view.count) }}
          </div>
        </RouterLink>
      </div>
    </section>

    <div class="grid gap-8 lg:grid-cols-[minmax(0,1fr)_20rem]">
      <section aria-labelledby="recent-title" class="min-w-0">
        <div class="mb-3 flex items-center justify-between">
          <h2 id="recent-title" class="text-[15px] font-semibold tracking-tight">{{ t('home.recent') }}</h2>
          <Button variant="link" size="sm" as="a" :href="router.resolve('/documents').href" @click.prevent="router.push('/documents')">
            {{ t('home.viewAll') }} <ArrowRight class="size-3.5" />
          </Button>
        </div>
        <div v-if="recent.isPending.value" class="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-4">
          <Skeleton v-for="i in 8" :key="i" class="aspect-[3/4.4] rounded-lg" />
        </div>
        <EmptyState
          v-else-if="isEmpty || !recentDocs.length"
          :icon="FileText"
          :title="t('home.emptyTitle')"
          :description="t('home.emptyBody')"
          class="rounded-xl border border-dashed border-border-strong"
        >
          <Button @click="ui.openFilePicker()"><Upload /> {{ t('actions.upload') }}</Button>
        </EmptyState>
        <div v-else class="grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-4">
          <RouterLink
            v-for="doc in recentDocs.slice(0, 8)"
            :key="doc.id"
            :to="`/documents/${doc.id}`"
            class="rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <DocumentCard :doc="doc" :lookups="look.card(doc)" />
          </RouterLink>
        </div>
      </section>

      <aside class="flex flex-col gap-4">
        <section class="rounded-xl border border-border bg-card p-4 shadow-xs" aria-labelledby="inbox-title">
          <div class="flex items-center gap-2.5">
            <div class="flex size-8 items-center justify-center rounded-lg bg-primary-soft text-primary-text">
              <Inbox class="size-4" />
            </div>
            <h2 id="inbox-title" class="text-[15px] font-semibold tracking-tight">{{ t('home.inboxTitle') }}</h2>
          </div>
          <div class="mt-3 text-sm text-muted-foreground">
            <Skeleton v-if="stats.isPending.value" class="h-4 w-40" />
            <template v-else-if="reviewCount">
              {{ t('home.inboxPending', { count: reviewCount }, reviewCount) }}
            </template>
            <template v-else>{{ t('home.inboxClear') }}</template>
          </div>
          <Button v-if="reviewCount" variant="outline" size="sm" class="mt-3 w-full" @click="router.push('/inbox')">
            {{ t('home.reviewInbox') }} <ArrowRight class="size-3.5" />
          </Button>
        </section>

        <StarterPackDialog v-if="isAdmin" v-model:open="packsOpen" />
        <HomeYearCard />
        <HomeGapsCard />

        <section v-if="showChecklist" class="rounded-xl border border-border bg-card shadow-xs" aria-labelledby="checklist-title">
          <div class="flex items-start justify-between gap-2 p-4 pb-3">
            <div>
              <h2 id="checklist-title" class="text-[15px] font-semibold tracking-tight">{{ t('home.checklistTitle') }}</h2>
              <p class="mt-0.5 text-xs text-muted-foreground">
                {{ t('home.checklistProgress', { done: doneCount, total: actionable.length }) }}
              </p>
            </div>
            <Tip :content="t('home.checklistDismiss')">
              <Button variant="subtle" size="icon-sm" class="-mt-1 -mr-1" :aria-label="t('home.checklistDismiss')" @click="prefs.checklistDismissed = true">
                <X />
              </Button>
            </Tip>
          </div>
          <div class="mx-4 mb-2 h-1 overflow-hidden rounded-full bg-muted">
            <div class="h-full rounded-full bg-primary transition-[width] duration-200" :style="{ width: `${(doneCount / actionable.length) * 100}%` }" />
          </div>
          <ul class="p-2">
            <li v-for="item in checklist" :key="item.id">
              <component
                :is="item.done || item.soon ? 'div' : 'button'"
                :type="item.done || item.soon ? undefined : 'button'"
                :class="
                  cn(
                    'flex w-full items-start gap-3 rounded-lg p-2 text-left',
                    !item.done && !item.soon && 'hover:bg-hover',
                  )
                "
                @click="!item.done && !item.soon && item.action?.()"
              >
                <span
                  :class="
                    cn(
                      'mt-0.5 flex size-5 shrink-0 items-center justify-center rounded-full border',
                      item.done ? 'border-success bg-success text-white' : 'border-border-strong text-transparent',
                    )
                  "
                >
                  <Check class="size-3" stroke-width="3" />
                </span>
                <span class="min-w-0 flex-1">
                  <span :class="cn('flex items-center gap-2 text-[13px] font-medium', item.done && 'text-muted-foreground line-through')">
                    {{ item.title }}
                    <Badge v-if="item.soon" variant="outline">{{ t('common.comingSoon') }}</Badge>
                  </span>
                  <span v-if="!item.done" class="mt-0.5 block text-xs text-muted-foreground">{{ item.hint }}</span>
                </span>
              </component>
            </li>
          </ul>
        </section>
      </aside>
    </div>
  </div>
</template>
