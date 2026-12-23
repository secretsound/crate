<script setup lang="ts">
import { FileText, MessageCircle, SquarePen } from '@lucide/vue'
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ai, type Citation } from '@/api/ai'
import AnswerText from '@/components/ai/AnswerText.vue'
import AskDocuments from '@/components/ai/AskDocuments.vue'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Spinner from '@/components/ui/Spinner.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { useIsMobile } from '@/composables/useBreakpoints'
import { conversationDocs } from '@/lib/ask-answer'
import { notifyError } from '@/lib/notify'

interface Turn {
  role: 'user' | 'assistant'
  content: string
  citations?: Citation[]
}

const { t } = useI18n()
const isMobile = useIsMobile()
const message = ref('')
const conversationId = ref('')
const busy = ref(false)
const turns = ref<Turn[]>([])
const scroller = ref<HTMLElement | null>(null)
const activeCite = ref('')
const activeDoc = ref('')
const docsOpen = ref(false)

const examples = computed(() => [t('ai.askExamples.pets'), t('ai.askExamples.bills'), t('ai.askExamples.soon')])
const docs = computed(() => conversationDocs(turns.value))
const storageKey = 'crate.ask'

function remember() {
  try {
    if (!turns.value.length) {
      sessionStorage.removeItem(storageKey)
      return
    }
    sessionStorage.setItem(storageKey, JSON.stringify({ conversationId: conversationId.value, turns: turns.value }))
  } catch {
    // Private browsing can refuse storage. The conversation still works for this visit.
  }
}

watch([turns, conversationId], remember, { deep: true })

onMounted(() => {
  const raw = sessionStorage.getItem(storageKey)
  if (!raw) return
  try {
    const saved = JSON.parse(raw) as { conversationId?: unknown; turns?: unknown }
    if (!Array.isArray(saved.turns)) return
    const restored = saved.turns.flatMap((turn): Turn[] => {
      if (!turn || typeof turn !== 'object') return []
      const item = turn as Turn
      if ((item.role !== 'user' && item.role !== 'assistant') || typeof item.content !== 'string') return []
      const citations = Array.isArray(item.citations)
        ? item.citations.filter((cite): cite is Citation => !!cite && typeof cite === 'object' && typeof (cite as Citation).documentId === 'string')
        : undefined
      return [{ role: item.role, content: item.content, citations }]
    })
    if (!restored.length) return
    turns.value = restored
    conversationId.value = typeof saved.conversationId === 'string' ? saved.conversationId : ''
    void scrollToEnd()
  } catch {
    sessionStorage.removeItem(storageKey)
  }
})

function passageKey(turn: number, source: number) {
  return `${turn}:${source}`
}

async function showDoc(id: string) {
  activeDoc.value = id
  if (isMobile.value) docsOpen.value = true
  await nextTick()
  document.getElementById(`ask-doc-${id}`)?.scrollIntoView({ block: 'nearest', behavior: 'smooth' })
}

function focusCite(turn: number, n: number) {
  activeCite.value = passageKey(turn, n)
  const id = turns.value[turn]?.citations?.[n - 1]?.documentId
  if (id) void showDoc(id)
}

async function scrollToEnd() {
  await nextTick()
  scroller.value?.scrollTo({ top: scroller.value.scrollHeight, behavior: 'smooth' })
}

async function send() {
  const text = message.value.trim()
  if (!text || busy.value) return
  message.value = ''
  turns.value.push({ role: 'user', content: text })
  busy.value = true
  await scrollToEnd()
  try {
    const res = await ai.chat({ message: text, conversationId: conversationId.value || undefined })
    conversationId.value = res.conversationId
    turns.value.push({ role: 'assistant', content: res.answer, citations: res.citations })
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  } finally {
    busy.value = false
    await scrollToEnd()
  }
}

function ask(question: string) {
  message.value = question
  void send()
}

function reset() {
  turns.value = []
  conversationId.value = ''
  activeCite.value = ''
  activeDoc.value = ''
  docsOpen.value = false
  message.value = ''
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <header class="flex flex-col gap-2 border-b border-border px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-6">
      <div class="min-w-0">
        <h1 class="text-lg font-semibold tracking-tight">{{ t('ai.askTitle') }}</h1>
        <p class="text-sm text-muted-foreground">{{ t('ai.askBody') }}</p>
      </div>
      <div v-if="turns.length" class="flex shrink-0 items-center gap-2">
        <Button v-if="isMobile" variant="outline" size="sm" data-testid="ask-docs" @click="docsOpen = true">
          <FileText /> {{ t('ai.askDocuments') }}
          <span v-if="docs.length" class="tabular">{{ docs.length }}</span>
        </Button>
        <Button variant="outline" size="sm" data-testid="ask-new" @click="reset">
          <SquarePen /> {{ t('ai.askNew') }}
        </Button>
      </div>
    </header>

    <div class="flex min-h-0 flex-1">
    <div class="flex min-w-0 flex-1 flex-col">
    <div ref="scroller" class="min-h-0 flex-1 overflow-y-auto">
      <div v-if="!turns.length" class="flex h-full items-center justify-center">
        <EmptyState :icon="MessageCircle" :title="t('ai.askEmptyTitle')" :description="t('ai.askEmpty')" data-testid="ask-empty">
          <Button v-for="question in examples" :key="question" variant="outline" size="sm" data-testid="ask-example" @click="ask(question)">
            {{ question }}
          </Button>
        </EmptyState>
      </div>

      <ol v-else class="mx-auto flex max-w-3xl flex-col gap-6 px-4 py-6 sm:px-6">
        <li v-for="(turn, i) in turns" :key="i" class="flex" :class="turn.role === 'user' ? 'justify-end' : ''">
          <p
            v-if="turn.role === 'user'"
            class="max-w-[32rem] rounded-2xl bg-primary px-4 py-2.5 text-sm whitespace-pre-wrap text-primary-foreground"
          >
            {{ turn.content }}
          </p>
          <div v-else class="min-w-0 flex-1" data-testid="ask-answer">
            <AnswerText :content="turn.content" :citations="turn.citations" @cite="focusCite(i, $event)" />
            <div v-if="turn.citations?.length" class="mt-2 flex flex-wrap gap-1.5">
              <button
                v-for="(cite, j) in turn.citations"
                :key="j"
                type="button"
                class="inline-flex max-w-full items-center gap-1.5 rounded-md border border-border bg-card px-1.5 py-0.5 text-left text-xs text-muted-foreground hover:bg-hover"
                :class="activeCite === passageKey(i, j + 1) ? 'border-ring bg-muted text-foreground' : ''"
                data-testid="ask-source"
                @click="focusCite(i, j + 1)"
              >
                <span class="font-semibold text-foreground tabular">{{ j + 1 }}</span>
                <span class="max-w-44 truncate">{{ cite.title || t('ai.askUntitled') }}</span>
                <span v-if="cite.page" class="shrink-0">{{ t('ai.page', { page: cite.page }) }}</span>
              </button>
            </div>
          </div>
        </li>
        <li v-if="busy" class="flex items-center gap-2 text-sm text-muted-foreground" role="status">
          <Spinner /> {{ t('ai.askThinking') }}
        </li>
      </ol>
    </div>

    <form class="border-t border-border bg-background px-4 py-3 sm:px-6" @submit.prevent="send">
      <div class="mx-auto max-w-3xl">
        <div class="flex items-end gap-2 rounded-xl border border-input bg-background p-2 shadow-xs focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/20">
          <Textarea
            v-model="message"
            rows="1"
            :placeholder="t('ai.askPlaceholder')"
            data-testid="ask-input"
            class="max-h-40 min-h-0 flex-1 resize-none border-0 bg-transparent px-2 py-1.5 shadow-none focus-visible:border-transparent focus-visible:ring-0"
            @keydown.enter.exact.prevent="send"
          />
          <Button type="submit" size="sm" data-testid="ask-send" :loading="busy" :disabled="!message.trim()">{{ t('ai.send') }}</Button>
        </div>
        <p class="mt-1.5 text-center text-xs text-subtle-foreground">{{ t('ai.askHint') }}</p>
      </div>
    </form>
    </div>

    <aside
      v-if="!isMobile && turns.length"
      class="flex w-72 shrink-0 flex-col border-l border-border bg-surface xl:w-80"
      :aria-label="t('ai.askDocuments')"
      data-testid="ask-docs-pane"
    >
      <h2 class="flex items-center gap-2 border-b border-border px-3 py-2.5 text-sm font-medium">
        <FileText class="size-3.5 text-muted-foreground" />
        {{ t('ai.askDocuments') }}
        <span v-if="docs.length" class="text-xs font-normal text-muted-foreground tabular">{{ docs.length }}</span>
      </h2>
      <div class="min-h-0 flex-1 overflow-y-auto scrollbar-thin">
        <p v-if="!docs.length" class="px-3 py-4 text-sm text-muted-foreground">{{ t('ai.askDocumentsEmpty') }}</p>
        <AskDocuments v-else :docs="docs" :active-id="activeDoc" />
      </div>
    </aside>
    </div>

    <Dialog v-if="isMobile" v-model:open="docsOpen" :title="t('ai.askDocuments')" body-class="px-0">
      <p v-if="!docs.length" class="px-5 text-sm text-muted-foreground">{{ t('ai.askDocumentsEmpty') }}</p>
      <AskDocuments v-else :docs="docs" :active-id="activeDoc" />
    </Dialog>
  </div>
</template>
