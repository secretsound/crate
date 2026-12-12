<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ScanProfile } from '@/api'

/** One line describing a scan profile: source, resolution, color and format. */
const props = defineProps<{ profile: ScanProfile }>()
const { t } = useI18n()

const text = computed(() => {
  const p = props.profile
  const source = p.source === 'adf' ? (p.duplex ? t('capture.profile.adfDuplex') : t('capture.profile.adf')) : t('capture.profile.flatbed')
  return [source, `${p.dpi} dpi`, t(`capture.profile.colors.${p.colorMode}`), p.format.toUpperCase()].join(' · ')
})
</script>

<template>
  <span>{{ text }}</span>
</template>
