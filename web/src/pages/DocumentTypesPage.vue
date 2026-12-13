<script setup lang="ts">
import { Shapes } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import TaxonomyManager from '@/components/common/TaxonomyManager.vue'
import StarterSetButton from '@/components/smart/StarterSetButton.vue'
import KindSensitivityCard from '@/components/access/KindSensitivityCard.vue'
import KindExtractionCard from '@/components/smart/KindExtractionCard.vue'
import { useDocumentTypes } from '@/queries'

const { t } = useI18n()
const list = useDocumentTypes()
</script>

<template>
  <TaxonomyManager
    kind="documentTypes"
    filter-param="kind"
    :items="list.data.value"
    :loading="list.isPending.value"
    :title="t('taxonomy.documentTypesTitle')"
    :subtitle="t('taxonomy.documentTypesSubtitle')"
    :new-label="t('taxonomy.documentTypesNew')"
    :empty-title="t('taxonomy.documentTypesEmptyTitle')"
    :empty-body="t('taxonomy.documentTypesEmptyBody')"
    :empty-icon="Shapes"
  >
    <template #actions>
      <StarterSetButton />
    </template>
  </TaxonomyManager>
  <KindExtractionCard />
  <KindSensitivityCard />
</template>
