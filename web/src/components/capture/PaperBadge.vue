<script setup lang="ts">
import { Archive, Shredder } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PaperStatus } from '@/api'
import Badge from '@/components/ui/Badge.vue'

/** Whether the paper original can be shredded, as a badge. */
const props = defineProps<{ status: PaperStatus | '' | undefined; hideUnknown?: boolean }>()
const { t } = useI18n()
const kind = computed(() => props.status || 'unknown')
</script>

<template>
  <Badge
    v-if="!(hideUnknown && kind === 'unknown')"
    :variant="kind === 'shred_ok' ? 'success' : kind === 'keep_original' ? 'warning' : 'neutral'"
    :data-paper="kind"
  >
    <Shredder v-if="kind === 'shred_ok'" />
    <Archive v-else-if="kind === 'keep_original'" />
    {{ t(`capture.paper.${kind}`) }}
  </Badge>
</template>
