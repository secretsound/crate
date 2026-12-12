<script setup lang="ts">
import { AlertCircle, CheckCircle2, Clock } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import type { DocumentStatus } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Spinner from '@/components/ui/Spinner.vue'

defineProps<{ status: DocumentStatus; hideReady?: boolean }>()
const { t } = useI18n()
</script>

<template>
  <Badge v-if="status === 'processing'" variant="accent"><Spinner class="size-3" /> {{ t('status.processing') }}</Badge>
  <Badge v-else-if="status === 'pending'" variant="neutral"><Clock /> {{ t('status.pending') }}</Badge>
  <Badge v-else-if="status === 'failed'" variant="destructive"><AlertCircle /> {{ t('status.failed') }}</Badge>
  <Badge v-else-if="!hideReady" variant="success"><CheckCircle2 /> {{ t('status.ready') }}</Badge>
</template>
