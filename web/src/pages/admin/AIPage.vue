<script setup lang="ts">
import { Eye, MessageSquareText, ScanSearch } from '@lucide/vue'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ai, type AIConfig, type AIMatching, type AIRole } from '@/api/ai'
import ActivityCard from '@/components/ai/ActivityCard.vue'
import OcrRoutingCard from '@/components/ai/OcrRoutingCard.vue'
import VoiceMemoCard from '@/components/ai/VoiceMemoCard.vue'
import MatchingCard from '@/components/ai/MatchingCard.vue'
import ModelRoleCard, { type RoleForm } from '@/components/ai/ModelRoleCard.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { notify, notifyError } from '@/lib/notify'

const { t } = useI18n()
const qc = useQueryClient()
const settings = useQuery({ queryKey: ['ai-settings'], queryFn: () => ai.settings() })

const emptyRole = (): RoleForm => ({ provider: '', baseUrl: '', model: '', apiKey: '', hasKey: false })
const toForm = (r: AIRole): RoleForm => ({ provider: r.provider, baseUrl: r.baseUrl, model: r.model, apiKey: '', hasKey: !!r.hasKey })

const form = reactive({
  enabled: false,
  localOnly: false,
  neighborK: 8,
  embedding: emptyRole(),
  language: emptyRole(),
  matching: {
    autoApplyThreshold: 0.82,
    suggestThreshold: 0.6,
    targets: { tags: true, entities: true, senders: true, kinds: true, folders: false },
    allowCreateNew: true,
    useLanguageModel: true,
    maxCandidates: 8,
  } as AIMatching,
})
const backend = ref('')
const busy = ref(false)

watch(
  settings.data,
  (cfg) => {
    if (!cfg) return
    form.enabled = cfg.enabled
    form.localOnly = cfg.localOnly
    form.neighborK = cfg.neighborK || 8
    form.embedding = toForm(cfg.embedding)
    form.language = toForm(cfg.language)
    form.matching = { ...cfg.matching, targets: { ...cfg.matching.targets } }
    backend.value = cfg.vectorBackend ?? ''
  },
  { immediate: true },
)

const roleBody = (r: RoleForm): Partial<AIRole> => ({ provider: r.provider, baseUrl: r.baseUrl, model: r.model, apiKey: r.apiKey || undefined })

/** Matching runs once AI is on and there is a model to work with. */
const matchingActive = computed(() => {
  const cfg = settings.data.value
  return !!cfg && cfg.enabled && !!(cfg.embedding.provider || cfg.language.provider)
})

async function save() {
  busy.value = true
  try {
    const body: Partial<AIConfig> = {
      enabled: form.enabled,
      localOnly: form.localOnly,
      neighborK: form.neighborK,
      embedding: roleBody(form.embedding) as AIRole,
      language: roleBody(form.language) as AIRole,
      matching: form.matching,
    }
    const saved = await ai.saveSettings(body)
    qc.setQueryData(['ai-settings'], saved)
    void qc.invalidateQueries({ queryKey: ['ai-activity'] })
    notify(t('ai.saved'))
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-5xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('ai.pageTitle')" :subtitle="t('ai.pageSubtitle')">
      <Button :loading="busy" :disabled="settings.isPending.value" data-testid="ai-save" @click="save">{{ t('common.save') }}</Button>
    </PageHeader>

    <div v-if="settings.isPending.value" class="grid gap-4" aria-busy="true">
      <Skeleton class="h-24 rounded-xl" />
      <div class="grid gap-4 md:grid-cols-2"><Skeleton class="h-72 rounded-xl" /><Skeleton class="h-72 rounded-xl" /></div>
    </div>

    <form v-else class="grid gap-5" data-testid="ai-page" @submit.prevent="save">
      <!-- Master switches -->
      <section class="grid gap-4 rounded-xl border border-border bg-card p-5 shadow-xs" :aria-label="t('ai.general')">
        <div class="flex items-center justify-between gap-3">
          <div>
            <div id="ai-enabled-label" class="text-sm font-medium">{{ t('ai.enabled') }}</div>
            <p class="text-xs text-muted-foreground">{{ t('ai.enabledHint') }}</p>
          </div>
          <Switch v-model="form.enabled" aria-labelledby="ai-enabled-label" data-testid="ai-enabled" />
        </div>
        <div class="flex items-center justify-between gap-3 border-t border-border pt-4">
          <div>
            <div id="ai-local-label" class="text-sm font-medium">{{ t('ai.localOnly') }}</div>
            <p class="text-xs text-muted-foreground">{{ t('ai.localOnlyHint') }}</p>
          </div>
          <Switch v-model="form.localOnly" aria-labelledby="ai-local-label" data-testid="ai-local-only" />
        </div>
      </section>

      <!-- Models -->
      <div class="grid gap-5 md:grid-cols-2">
        <ModelRoleCard
          v-model="form.embedding"
          role="embedding"
          :icon="ScanSearch"
          :title="t('ai.roles.embedding.title')"
          :body="t('ai.roles.embedding.body')"
          :allow-anthropic="false"
          model-placeholder="nomic-embed-text"
        />
        <ModelRoleCard
          v-model="form.language"
          role="language"
          :icon="MessageSquareText"
          :title="t('ai.roles.language.title')"
          :body="t('ai.roles.language.body')"
          :allow-anthropic="true"
          model-placeholder="llama3.1"
        />
      </div>

      <section class="flex items-center gap-3 rounded-xl border border-dashed border-border bg-muted/30 p-4 opacity-80" aria-labelledby="ai-vision-title" data-testid="ai-role-vision">
        <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground"><Eye class="size-4" /></div>
        <div class="min-w-0 flex-1">
          <h2 id="ai-vision-title" class="flex items-center gap-2 text-sm font-medium">{{ t('ai.roles.vision.title') }}<Badge variant="outline">{{ t('ai.comingSoon') }}</Badge></h2>
          <p class="text-xs text-muted-foreground">{{ t('ai.roles.vision.body') }}</p>
        </div>
      </section>

      <MatchingCard v-model="form.matching" />
      <OcrRoutingCard />
      <VoiceMemoCard />

      <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Button type="submit" :loading="busy">{{ t('common.save') }}</Button>
        <p v-if="backend" class="text-xs text-muted-foreground">{{ t('ai.vectorBackend', { backend }) }}</p>
      </div>
      <p class="-mt-3 text-xs text-muted-foreground">{{ t('ai.sqliteVecNote') }}</p>

      <ActivityCard :active="matchingActive" />
    </form>
  </div>
</template>
