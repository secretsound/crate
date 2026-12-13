<script setup lang="ts">
import { Tag } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import TaxonomyManager from '@/components/common/TaxonomyManager.vue'
import StarterSetButton from '@/components/smart/StarterSetButton.vue'
import { useTags } from '@/queries'

const { t } = useI18n()
const tags = useTags()
</script>

<template>
  <TaxonomyManager
    kind="tags"
    filter-param="tag"
    :items="tags.data.value"
    :loading="tags.isPending.value"
    :title="t('tags.title')"
    :subtitle="t('tags.subtitle')"
    :new-label="t('tags.new')"
    :empty-title="t('tags.emptyTitle')"
    :empty-body="t('tags.emptyBody')"
    :empty-icon="Tag"
  >
    <template #actions>
      <StarterSetButton />
    </template>
  </TaxonomyManager>
</template>
