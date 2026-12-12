<script setup lang="ts">
import { MessageCircle } from '@lucide/vue'
import { nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RouterLink } from 'vue-router'
import { ai, type Citation } from '@/api/ai'
import Button from '@/components/ui/Button.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { notifyError } from '@/lib/notify'

interface Turn {
  role: 'user' | 'assistant'
  content: string
  citations?: Citation[]
}

const { t } = useI18n()
const message = ref('')
const conversationId = ref('')
const busy = ref(false)
const turns = ref<Turn[]>([])
const scroller = ref<HTMLElement | null>(null)

async function send() {
  const text = message.value.trim()
  if (!text || busy.value) return
  message.value = ''
  turns.value.push({ role: 'user', content: text })
  busy.value = true
  await nextTick()
  scroller.value?.scrollTo({ top: scroller.value.scrollHeight })
  try {
    const res = await ai.chat({ message: text, conversationId: conversationId.value || undefined })
    conversationId.value = res.conversationId
    turns.value.push({ role: 'assistant', content: res.answer, citations: res.citations })
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  } finally {
    busy.value = false
    await nextTick()
    scroller.value?.scrollTo({ top: scroller.value.scrollHeight })
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <header class="border-b border-border px-4 py-3 sm:px-6">
      <h1 class="text-lg font-semibold tracking-tight">{{ t('ai.askTitle') }}</h1>
      <p class="text-sm text-muted-foreground">{{ t('ai.askBody') }}</p>
    </header>
    <div ref="scroller" class="min-h-0 flex-1 overflow-y-auto px-4 py-4 sm:px-6">
      <div v-if="!turns.length" class="flex h-full flex-col items-center justify-center gap-2 text-center text-muted-foreground">
        <MessageCircle class="size-8 opacity-60" />
        <p class="max-w-sm text-sm">{{ t('ai.askEmpty') }}</p>
      </div>
      <ol v-else class="mx-auto flex max-w-2xl flex-col gap-4">
        <li v-for="(turn, i) in turns" :key="i" :class="turn.role === 'user' ? 'self-end' : 'self-start'" class="max-w-[40rem]">
          <div :class="turn.role === 'user' ? 'bg-primary text-primary-foreground' : 'border border-border bg-card'" class="rounded-xl px-3 py-2 text-sm whitespace-pre-wrap">
            {{ turn.content }}
          </div>
          <ul v-if="turn.citations?.length" class="mt-2 flex flex-col gap-1">
            <li v-for="(cite, j) in turn.citations" :key="j">
              <RouterLink :to="`/documents/${cite.documentId}`" class="text-xs text-primary-text hover:underline">
                {{ cite.title }}<template v-if="cite.page"> · {{ t('ai.page', { page: cite.page }) }}</template>
              </RouterLink>
              <p v-if="cite.snippet" class="text-xs text-muted-foreground">{{ cite.snippet }}</p>
            </li>
          </ul>
        </li>
      </ol>
    </div>
    <form class="border-t border-border px-4 py-3 sm:px-6" @submit.prevent="send">
      <div class="mx-auto flex max-w-2xl items-end gap-2">
        <Textarea v-model="message" rows="2" :placeholder="t('ai.askPlaceholder')" class="min-h-0 flex-1" @keydown.enter.exact.prevent="send" />
        <Button type="submit" :loading="busy" :disabled="!message.trim()">{{ t('ai.send') }}</Button>
      </div>
    </form>
  </div>
</template>
