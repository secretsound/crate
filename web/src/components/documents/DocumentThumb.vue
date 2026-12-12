<script setup lang="ts">
import { AlertCircle, FileText, Image as ImageIcon } from '@lucide/vue'
import { computed, ref, watch, type HTMLAttributes } from 'vue'
import type { Document } from '@/api'
import { documents } from '@/api'
import Spinner from '@/components/ui/Spinner.vue'
import { cn } from '@/lib/utils'
import { isImage, mimeLabel } from '@/lib/format'

const props = withDefaults(
  defineProps<{ doc: Document; class?: HTMLAttributes['class']; fit?: 'cover' | 'contain'; showType?: boolean }>(),
  { fit: 'cover' },
)

const failed = ref(false)
const loaded = ref(false)
const pending = computed(() => props.doc.status === 'pending' || props.doc.status === 'processing')
// bust the cache when the document finishes processing
const src = computed(() => documents.thumbnailUrl(props.doc.id, `${props.doc.status}-${props.doc.updatedAt}`))
watch(src, () => {
  failed.value = false
  loaded.value = false
})
</script>

<template>
  <div :class="cn('relative overflow-hidden bg-muted', props.class)">
    <img
      v-if="!failed && props.doc.status !== 'pending'"
      :src="src"
      alt=""
      loading="lazy"
      decoding="async"
      draggable="false"
      :class="
        cn(
          'h-full w-full transition-opacity duration-200',
          fit === 'cover' ? 'object-cover object-top' : 'object-contain',
          loaded ? 'opacity-100' : 'opacity-0',
        )
      "
      @load="loaded = true"
      @error="failed = true"
    />
    <div
      v-if="failed || props.doc.status === 'pending' || !loaded"
      class="absolute inset-0 flex flex-col items-center justify-center gap-1.5 text-subtle-foreground"
    >
      <Spinner v-if="pending" class="size-5" />
      <AlertCircle v-else-if="props.doc.status === 'failed'" class="size-6 text-destructive/70" />
      <ImageIcon v-else-if="isImage(props.doc.mimeType)" class="size-6" />
      <FileText v-else class="size-6" />
    </div>
    <span
      v-if="showType"
      class="absolute bottom-1.5 left-1.5 rounded bg-background/90 px-1 py-px text-[10px] font-semibold tracking-wide text-muted-foreground shadow-xs"
      >{{ mimeLabel(props.doc.mimeType, props.doc.originalFilename) }}</span
    >
  </div>
</template>
