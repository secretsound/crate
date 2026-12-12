<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PageHeader from '@/components/common/PageHeader.vue'
import ArchiveSection from '@/components/settings/ArchiveSection.vue'
import BackupConfigCard from '@/components/system/BackupConfigCard.vue'
import BackupHistory from '@/components/system/BackupHistory.vue'
import SidecarCard from '@/components/system/SidecarCard.vue'
import StarterPacksCard from '@/components/smart/StarterPacksCard.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { useSystemConfig } from '@/queries/reliability'

const { t } = useI18n()
const config = useSystemConfig()
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('admin.dataTitle')" :subtitle="t('admin.dataSubtitle')" />
    <div class="flex flex-col gap-6">
      <BackupConfigCard />
      <BackupHistory />
      <SidecarCard v-if="config.data.value" :config="config.data.value" />
      <Skeleton v-else-if="config.isPending.value" class="h-40 rounded-xl" />
      <StarterPacksCard />
      <ArchiveSection />
    </div>
  </div>
</template>
