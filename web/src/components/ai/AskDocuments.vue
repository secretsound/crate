<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { passagePreview, type ConversationDoc } from '@/lib/ask-answer'

defineProps<{ docs: ConversationDoc[]; activeId?: string }>()

const { t } = useI18n()
const open = ref<Set<string>>(new Set())

function shown(doc: ConversationDoc) {
  if (open.value.has(doc.documentId)) {
    const clean = doc.snippet.replace(/\s+/g, ' ').trim()
    return { text: clean, truncated: clean.length > 140 }
  }
  return passagePreview(doc.snippet, 140)
}

function toggle(id: string) {
  const next = new Set(open.value)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  open.value = next
}
</script>

<template>
  <ol>
    <li
      v-for="(doc, i) in docs"
      :id="`ask-doc-${doc.documentId}`"
      :key="doc.documentId"
      class="border-b border-border px-3 py-2.5 last:border-b-0"
      :class="activeId === doc.documentId ? 'bg-muted shadow-[inset_2px_0_0_var(--primary)]' : ''"
      data-testid="ask-doc"
    >
      <div class="flex items-start gap-2">
        <span class="mt-0.5 w-4 shrink-0 text-right text-[11px] font-semibold text-muted-foreground tabular">{{ i + 1 }}</span>
        <div class="min-w-0 flex-1">
          <RouterLink :to="`/documents/${doc.documentId}`" class="line-clamp-2 text-[13px] font-medium leading-snug text-foreground hover:underline">
            {{ doc.title || t('ai.askUntitled') }}
          </RouterLink>
          <p v-if="doc.pages.length" class="mt-0.5 text-[11px] text-muted-foreground">
            {{ doc.pages.map((page) => t('ai.page', { page })).join(', ') }}
          </p>
          <p v-if="doc.snippet" class="mt-1 text-xs leading-relaxed text-muted-foreground">{{ shown(doc).text }}</p>
          <button
            v-if="doc.snippet && (shown(doc).truncated || open.has(doc.documentId))"
            type="button"
            class="mt-1 text-[11px] font-medium text-primary-text hover:underline"
            @click="toggle(doc.documentId)"
          >
            {{ open.has(doc.documentId) ? t('ai.askHidePassage') : t('ai.askShowPassage') }}
          </button>
        </div>
      </div>
    </li>
  </ol>
</template>
