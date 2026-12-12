<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Badge from '@/components/ui/Badge.vue'
import { useScannerStatus } from '@/queries/capture'

/** Online / offline pill from the scanner's own status endpoint. */
const props = defineProps<{ id: string }>()
const { t } = useI18n()
const status = useScannerStatus(() => props.id)
const online = computed(() => status.data.value?.online)
</script>

<template>
  <Badge v-if="status.isPending.value" variant="neutral">{{ t('capture.scanners.checking') }}</Badge>
  <Badge v-else-if="online" variant="success" :title="status.data.value?.state">{{ t('capture.scanners.online') }}</Badge>
  <Badge v-else variant="destructive" :title="status.data.value?.error">{{ t('capture.scanners.offline') }}</Badge>
</template>
