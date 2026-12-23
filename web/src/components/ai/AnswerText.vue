<script setup lang="ts">
import type { Citation } from '@/api/ai'
import { parseAnswer } from '@/lib/ask-answer'

defineProps<{ content: string; citations?: Citation[] }>()
const emit = defineEmits<{ cite: [n: number] }>()

const blocks = (content: string) => parseAnswer(content)

function citeLabel(citations: Citation[] | undefined, n: number) {
  const title = citations?.[n - 1]?.title
  return title ? `${n}. ${title}` : String(n)
}
</script>

<template>
  <div class="text-[15px] leading-relaxed">
    <template v-for="(block, bi) in blocks(content)" :key="bi">
      <p v-if="block.type === 'p'" class="mb-3 last:mb-0">
        <template v-for="(part, pi) in block.inlines" :key="pi">
          <strong v-if="part.type === 'strong'" class="font-semibold">{{ part.text }}</strong>
          <button
            v-else-if="part.type === 'cite' && citations && part.n <= citations.length"
            type="button"
            class="mx-px inline-flex h-5 min-w-5 items-center justify-center rounded-md bg-muted px-1 align-baseline text-[11px] font-semibold text-primary-text hover:bg-hover"
            :aria-label="citeLabel(citations, part.n)"
            @click="emit('cite', part.n)"
          >
            {{ part.n }}
          </button>
          <template v-else>{{ part.type === 'cite' ? `[${part.n}]` : part.text }}</template>
        </template>
      </p>
      <ul v-else class="mb-3 list-disc space-y-1.5 pl-5 last:mb-0">
        <li v-for="(item, ii) in block.items" :key="ii">
          <template v-for="(part, pi) in item" :key="pi">
            <strong v-if="part.type === 'strong'" class="font-semibold">{{ part.text }}</strong>
            <button
              v-else-if="part.type === 'cite' && citations && part.n <= citations.length"
              type="button"
              class="mx-px inline-flex h-5 min-w-5 items-center justify-center rounded-md bg-muted px-1 align-baseline text-[11px] font-semibold text-primary-text hover:bg-hover"
              :aria-label="citeLabel(citations, part.n)"
              @click="emit('cite', part.n)"
            >
              {{ part.n }}
            </button>
            <template v-else>{{ part.type === 'cite' ? `[${part.n}]` : part.text }}</template>
          </template>
        </li>
      </ul>
    </template>
  </div>
</template>
