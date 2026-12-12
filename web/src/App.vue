<script setup lang="ts">
import { TooltipProvider } from 'reka-ui'
import { Toaster } from 'vue-sonner'
import { computed, watchEffect } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { usePreferences } from '@/stores/preferences'
import { useIsMobile } from '@/composables/useBreakpoints'

const prefs = usePreferences()
const route = useRoute()
const { t } = useI18n()
const isMobile = useIsMobile()

watchEffect(() => {
  const key = route.meta.title
  document.title = key ? `${t(key)} · Crate` : 'Crate'
})

const toasterTheme = computed(() => (prefs.isDark ? 'dark' : 'light'))
</script>

<template>
  <TooltipProvider :delay-duration="400" :skip-delay-duration="200">
    <RouterView />
    <Toaster
      :theme="toasterTheme"
      :position="isMobile ? 'top-center' : 'bottom-right'"
      :visible-toasts="4"
      close-button
      :toast-options="{ duration: 4000 }"
    />
  </TooltipProvider>
</template>
