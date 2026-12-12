<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PageHeader from '@/components/common/PageHeader.vue'
import ArchiveSection from '@/components/settings/ArchiveSection.vue'

const { t } = useI18n()
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('admin.dataTitle')" :subtitle="t('admin.dataSubtitle')" />
    <ArchiveSection />
  </div>
</template>
