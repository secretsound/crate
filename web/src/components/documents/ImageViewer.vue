<script setup lang="ts">
import { AlertCircle, Maximize2, Minus, Plus } from '@lucide/vue'
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from '@/components/ui/Button.vue'
import Spinner from '@/components/ui/Spinner.vue'
import Tip from '@/components/ui/Tip.vue'

const props = defineProps<{ src: string; alt: string }>()
const { t } = useI18n()
const zoom = ref(1)
const status = ref<'loading' | 'ready' | 'error'>('loading')
watch(
  () => props.src,
  () => (status.value = 'loading'),
)
</script>

<template>
  <div class="relative flex h-full min-h-0 flex-col bg-muted/50">
    <div class="flex min-h-0 flex-1 items-start justify-center overflow-auto p-6 scrollbar-thin">
      <div v-if="status === 'loading'" class="absolute inset-0 flex items-center justify-center"><Spinner class="size-5" /></div>
      <div v-if="status === 'error'" class="flex h-full flex-col items-center justify-center gap-2 text-sm text-muted-foreground">
        <AlertCircle class="size-5 text-destructive" /> {{ t('document.previewFailed') }}
      </div>
      <img
        v-show="status === 'ready'"
        :src="src"
        :alt="alt"
        class="max-w-none rounded-sm shadow-md transition-[width] duration-150"
        :style="{ width: `${zoom * 100}%`, maxWidth: zoom === 1 ? '100%' : 'none' }"
        @load="status = 'ready'"
        @error="status = 'error'"
      />
    </div>
    <div
      v-if="status === 'ready'"
      class="absolute bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-0.5 rounded-lg border border-border bg-popover/95 p-1 shadow-md backdrop-blur"
    >
      <Tip :content="t('document.zoomOut')">
        <Button variant="ghost" size="icon-sm" :aria-label="t('document.zoomOut')" :disabled="zoom <= 0.5" @click="zoom = Math.max(0.5, zoom - 0.25)"><Minus /></Button>
      </Tip>
      <span class="w-12 text-center text-xs font-medium tabular">{{ Math.round(zoom * 100) }}%</span>
      <Tip :content="t('document.zoomIn')">
        <Button variant="ghost" size="icon-sm" :aria-label="t('document.zoomIn')" :disabled="zoom >= 3" @click="zoom = Math.min(3, zoom + 0.25)"><Plus /></Button>
      </Tip>
      <Tip :content="t('document.fitWidth')">
        <Button variant="ghost" size="icon-sm" :aria-label="t('document.fitWidth')" @click="zoom = 1"><Maximize2 /></Button>
      </Tip>
    </div>
  </div>
</template>
