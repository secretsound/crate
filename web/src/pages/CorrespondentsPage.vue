<script setup lang="ts">
import { Users } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import TaxonomyManager from '@/components/common/TaxonomyManager.vue'
import { useCorrespondents } from '@/queries'

const { t } = useI18n()
const list = useCorrespondents()
</script>

<template>
  <TaxonomyManager
    kind="correspondents"
    filter-param="from"
    :items="list.data.value"
    :loading="list.isPending.value"
    :title="t('taxonomy.correspondentsTitle')"
    :subtitle="t('taxonomy.correspondentsSubtitle')"
    :new-label="t('taxonomy.correspondentsNew')"
    :empty-title="t('taxonomy.correspondentsEmptyTitle')"
    :empty-body="t('taxonomy.correspondentsEmptyBody')"
    :empty-icon="Users"
  />
</template>
