<script setup lang="ts">
import { Sparkles } from '@lucide/vue'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ai, type AIConfig } from '@/api/ai'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { notify, notifyError } from '@/lib/notify'

const { t } = useI18n()
const qc = useQueryClient()
const settings = useQuery({ queryKey: ['ai-settings'], queryFn: () => ai.settings() })

const form = reactive({
  enabled: false,
  localOnly: false,
  provider: '' as AIConfig['provider'],
  neighborK: 8,
  ollamaUrl: 'http://127.0.0.1:11434',
  ollamaModel: '',
  ollamaEmbed: '',
  openaiUrl: 'https://api.openai.com/v1',
  openaiModel: '',
  openaiEmbed: '',
  openaiKey: '',
  anthropicModel: '',
  anthropicKey: '',
})
const hasOpenai = ref(false)
const hasAnthropic = ref(false)
const backend = ref('')
const busy = ref(false)
const testing = ref(false)

watch(
  settings.data,
  (cfg) => {
    if (!cfg) return
    form.enabled = cfg.enabled
    form.localOnly = cfg.localOnly
    form.provider = cfg.provider
    form.neighborK = cfg.neighborK || 8
    form.ollamaUrl = cfg.ollama.baseUrl
    form.ollamaModel = cfg.ollama.model
    form.ollamaEmbed = cfg.ollama.embedModel
    form.openaiUrl = cfg.openai.baseUrl
    form.openaiModel = cfg.openai.model
    form.openaiEmbed = cfg.openai.embedModel
    form.anthropicModel = cfg.anthropic.model
    form.openaiKey = ''
    form.anthropicKey = ''
    hasOpenai.value = cfg.hasOpenaiKey
    hasAnthropic.value = cfg.hasAnthropicKey
    backend.value = cfg.vectorBackend ?? ''
  },
  { immediate: true },
)

async function save() {
  busy.value = true
  try {
    const saved = await ai.saveSettings({
      enabled: form.enabled,
      localOnly: form.localOnly,
      provider: form.provider,
      neighborK: form.neighborK,
      ollama: { baseUrl: form.ollamaUrl, model: form.ollamaModel, embedModel: form.ollamaEmbed },
      openai: { baseUrl: form.openaiUrl, model: form.openaiModel, embedModel: form.openaiEmbed },
      anthropic: { model: form.anthropicModel },
      hasOpenaiKey: false,
      hasAnthropicKey: false,
      openaiApiKey: form.openaiKey,
      anthropicApiKey: form.anthropicKey,
    })
    qc.setQueryData(['ai-settings'], saved)
    notify(t('ai.saved'))
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  } finally {
    busy.value = false
  }
}

async function test() {
  testing.value = true
  try {
    const res = await ai.test()
    notify(t('ai.testOk', { provider: res.provider }))
  } catch (err) {
    notifyError(t('ai.testFailed'), err)
  } finally {
    testing.value = false
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-ai" data-testid="settings-ai">
    <div class="flex items-start gap-3">
      <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Sparkles class="size-4" /></div>
      <div class="min-w-0 flex-1">
        <h2 id="s-ai" class="text-[15px] font-semibold tracking-tight">{{ t('ai.settingsTitle') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('ai.settingsBody') }}</p>
      </div>
    </div>

    <div v-if="settings.isPending.value" class="mt-4 text-sm text-muted-foreground">{{ t('common.loading') }}</div>
    <form v-else class="mt-4 grid gap-4" @submit.prevent="save">
      <div class="flex items-center justify-between gap-3">
        <div>
          <div class="text-sm font-medium">{{ t('ai.enabled') }}</div>
          <p class="text-xs text-muted-foreground">{{ t('ai.enabledHint') }}</p>
        </div>
        <Switch v-model="form.enabled" />
      </div>
      <div class="flex items-center justify-between gap-3">
        <div>
          <div class="text-sm font-medium">{{ t('ai.localOnly') }}</div>
          <p class="text-xs text-muted-foreground">{{ t('ai.localOnlyHint') }}</p>
        </div>
        <Switch v-model="form.localOnly" />
      </div>

      <div class="grid gap-1.5">
        <Label for="ai-provider">{{ t('ai.provider') }}</Label>
        <select id="ai-provider" v-model="form.provider" class="h-9 rounded-lg border border-input bg-background px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20">
          <option value="">{{ t('ai.providerNone') }}</option>
          <option value="ollama">{{ t('ai.providerOllama') }}</option>
          <option value="openai">{{ t('ai.providerOpenai') }}</option>
          <option value="anthropic">{{ t('ai.providerAnthropic') }}</option>
        </select>
      </div>

      <div v-if="form.provider === 'ollama'" class="grid gap-3">
        <div class="grid gap-1.5">
          <Label for="ai-ollama-url">{{ t('ai.baseUrl') }}</Label>
          <Input id="ai-ollama-url" v-model="form.ollamaUrl" />
        </div>
        <div class="grid gap-1.5">
          <Label for="ai-ollama-model">{{ t('ai.model') }}</Label>
          <Input id="ai-ollama-model" v-model="form.ollamaModel" placeholder="llama3.1" />
        </div>
        <div class="grid gap-1.5">
          <Label for="ai-ollama-embed">{{ t('ai.embedModel') }}</Label>
          <Input id="ai-ollama-embed" v-model="form.ollamaEmbed" :placeholder="t('ai.embedModelHint')" />
        </div>
      </div>

      <div v-else-if="form.provider === 'openai'" class="grid gap-3">
        <div class="grid gap-1.5">
          <Label for="ai-openai-url">{{ t('ai.baseUrl') }}</Label>
          <Input id="ai-openai-url" v-model="form.openaiUrl" />
        </div>
        <div class="grid gap-1.5">
          <Label for="ai-openai-model">{{ t('ai.model') }}</Label>
          <Input id="ai-openai-model" v-model="form.openaiModel" />
        </div>
        <div class="grid gap-1.5">
          <Label for="ai-openai-embed">{{ t('ai.embedModel') }}</Label>
          <Input id="ai-openai-embed" v-model="form.openaiEmbed" />
        </div>
        <div class="grid gap-1.5">
          <Label for="ai-openai-key">{{ t('ai.apiKey') }}</Label>
          <Input id="ai-openai-key" v-model="form.openaiKey" type="password" autocomplete="off" :placeholder="hasOpenai ? t('ai.keySaved') : ''" />
        </div>
      </div>

      <div v-else-if="form.provider === 'anthropic'" class="grid gap-3">
        <div class="grid gap-1.5">
          <Label for="ai-anthropic-model">{{ t('ai.model') }}</Label>
          <Input id="ai-anthropic-model" v-model="form.anthropicModel" placeholder="claude-sonnet-4-5" />
        </div>
        <div class="grid gap-1.5">
          <Label for="ai-anthropic-key">{{ t('ai.apiKey') }}</Label>
          <Input id="ai-anthropic-key" v-model="form.anthropicKey" type="password" autocomplete="off" :placeholder="hasAnthropic ? t('ai.keySaved') : ''" />
        </div>
        <p class="text-xs text-muted-foreground">{{ t('ai.anthropicEmbedHint') }}</p>
        <div class="grid gap-1.5">
          <Label for="ai-fallback-embed">{{ t('ai.embedModel') }}</Label>
          <Input id="ai-fallback-embed" v-model="form.ollamaEmbed" :placeholder="t('ai.anthropicEmbedPlaceholder')" />
        </div>
      </div>

      <p v-if="backend" class="text-xs text-muted-foreground">{{ t('ai.vectorBackend', { backend }) }}</p>
      <p class="text-xs text-muted-foreground">{{ t('ai.sqliteVecNote') }}</p>

      <div class="flex flex-wrap gap-2">
        <Button type="submit" :loading="busy">{{ t('common.save') }}</Button>
        <Button type="button" variant="outline" :loading="testing" :disabled="!form.enabled" @click="test">{{ t('ai.test') }}</Button>
      </div>
    </form>
  </section>
</template>
