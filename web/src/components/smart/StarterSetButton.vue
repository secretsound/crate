<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { starterSet } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { qk, queryClient, useMe } from '@/queries'

const { t } = useI18n()
const me = useMe()
const isAdmin = computed(() => me.data.value?.role === 'admin')
const busy = ref(false)

async function add() {
  busy.value = true
  try {
    const report = await starterSet.apply()
    notifySuccess(report.added === 0 ? t('taxonomy.starter.none') : t('taxonomy.starter.added', { n: report.added }))
    await queryClient.invalidateQueries({ queryKey: qk.documentTypes })
    await queryClient.invalidateQueries({ queryKey: qk.tags })
  } catch (err) {
    notifyError(t('taxonomy.starter.failed'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Button v-if="isAdmin" variant="outline" size="sm" :loading="busy" data-testid="starter-set-add" @click="add">
    {{ t('taxonomy.starter.add') }}
  </Button>
</template>
