<script setup lang="ts">
import { CalendarDays, FolderTree, GalleryVerticalEnd, LayoutGrid, List, Waypoints } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import SegmentedControl from '@/components/ui/SegmentedControl.vue'
import type { SegmentOption } from '@/components/ui/actions'
import type { ViewMode } from '@/stores/preferences'

const props = withDefaults(defineProps<{ allowFolders?: boolean; showComingSoon?: boolean }>(), {
  allowFolders: true,
  showComingSoon: true,
})
const model = defineModel<ViewMode>({ required: true })
const { t } = useI18n()

const options = computed<SegmentOption<ViewMode>[]>(() => {
  const soon = t('common.comingSoon')
  const list: SegmentOption<ViewMode>[] = []
  if (props.allowFolders) list.push({ value: 'folders', label: t('browse.viewFolders'), icon: FolderTree })
  list.push(
    { value: 'list', label: t('browse.viewList'), icon: List },
    { value: 'gallery', label: t('browse.viewGallery'), icon: LayoutGrid },
  )
  if (props.showComingSoon) {
    list.push(
      { value: 'timeline', label: t('browse.viewTimeline'), icon: GalleryVerticalEnd, hint: `${t('browse.viewTimeline')} · ${soon}` },
      { value: 'calendar', label: t('browse.viewCalendar'), icon: CalendarDays, hint: `${t('browse.viewCalendar')} · ${soon}` },
      { value: 'graph', label: t('browse.viewGraph'), icon: Waypoints, hint: `${t('browse.viewGraph')} · ${soon}` },
    )
  }
  return list
})
</script>

<template>
  <SegmentedControl v-model="model" :options="options" :label="t('browse.view')" icon-only />
</template>
