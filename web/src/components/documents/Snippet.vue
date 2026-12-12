<script setup lang="ts">
import { computed } from 'vue'
import { parseSnippet } from '@/lib/snippet'

/** Renders a server snippet as text nodes; only <mark> becomes markup. */
const props = defineProps<{ snippet: string }>()
const segments = computed(() => parseSnippet(props.snippet))
</script>

<template>
  <span
    ><template v-for="(seg, i) in segments" :key="i"
      ><mark v-if="seg.highlight">{{ seg.text }}</mark
      ><template v-else>{{ seg.text }}</template></template
    ></span
  >
</template>
