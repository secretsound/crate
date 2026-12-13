<script setup lang="ts">
import { Cloud, FolderOpen, Link2, Mail, MessageCircle, ScanLine } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import EmailPanel from '@/components/sources/EmailPanel.vue'
import CloudPanel from '@/components/sources/CloudPanel.vue'
import ScannerPanel from '@/components/sources/ScannerPanel.vue'
import TelegramPanel from '@/components/capture/TelegramPanel.vue'
import RequestsPanel from '@/components/sources/RequestsPanel.vue'
import FolderPanel from '@/components/sources/FolderPanel.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import type { SegmentOption } from '@/components/ui/actions'
import { useMe } from '@/queries'

type Tab = 'email' | 'cloud' | 'scanners' | 'chat' | 'requests' | 'folders'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const me = useMe()
const isAdmin = computed(() => me.data.value?.role === 'admin')

const tab = computed<Tab>({
  get() {
    const raw = route.query.tab
    const value = Array.isArray(raw) ? raw[0] : raw
    if (value === 'cloud' || value === 'scanners' || value === 'chat' || value === 'requests' || value === 'folders') return value
    return 'email'
  },
  set(value) {
    void router.replace({ query: { ...route.query, tab: value } })
  },
})

const options = computed<SegmentOption<Tab>[]>(() => [
  { value: 'email', label: t('sources.tabs.email'), icon: Mail },
  { value: 'cloud', label: t('sources.tabs.cloud'), icon: Cloud },
  { value: 'scanners', label: t('sources.tabs.scanners'), icon: ScanLine },
  { value: 'chat', label: t('sources.tabs.chat'), icon: MessageCircle },
  { value: 'requests', label: t('sources.tabs.requests'), icon: Link2 },
  { value: 'folders', label: t('sources.tabs.folders'), icon: FolderOpen },
])
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('sources.title')" :subtitle="t('sources.subtitle')" />
    <p v-if="me.isSuccess.value && !isAdmin" class="rounded-xl border border-border bg-card p-5 text-sm text-muted-foreground">
      {{ t('sources.adminOnly') }}
    </p>
    <template v-else-if="isAdmin">
      <div class="mb-6 overflow-x-auto">
        <SegmentedControl v-model="tab" :options="options" :label="t('sources.title')" size="sm" class="w-max" />
      </div>
      <EmailPanel v-if="tab === 'email'" />
      <CloudPanel v-else-if="tab === 'cloud'" />
      <ScannerPanel v-else-if="tab === 'scanners'" />
      <TelegramPanel v-else-if="tab === 'chat'" />
      <RequestsPanel v-else-if="tab === 'requests'" />
      <FolderPanel v-else />
    </template>
  </div>
</template>
