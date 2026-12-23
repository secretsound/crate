<script setup lang="ts">
import { CheckCircle2, XCircle } from '@lucide/vue'
import { computed, ref, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import { ai, type AIProvider, type AIRoleName } from '@/api/ai'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { errorMessage } from '@/lib/notify'

export interface RoleForm {
  provider: AIProvider
  baseUrl: string
  model: string
  apiKey: string
  hasKey: boolean
  oneAtATime: boolean
}

const props = defineProps<{
  role: AIRoleName
  title: string
  body: string
  icon: Component
  /** Anthropic cannot create embeddings. */
  allowAnthropic: boolean
  modelPlaceholder?: string
  disabled?: boolean
}>()
const form = defineModel<RoleForm>({ required: true })
const { t } = useI18n()

const testing = ref(false)
const result = ref<{ ok: boolean; text: string } | null>(null)

const defaultUrls: Record<string, string> = {
  ollama: 'http://127.0.0.1:11434',
  openai: 'https://api.openai.com/v1',
  anthropic: '',
}

const needsUrl = computed(() => form.value.provider === 'ollama' || form.value.provider === 'openai')
const needsKey = computed(() => form.value.provider === 'openai' || form.value.provider === 'anthropic')
const id = (name: string) => `ai-${props.role}-${name}`

function setProvider(provider: AIProvider) {
  form.value = { ...form.value, provider, baseUrl: defaultUrls[provider] ?? '', apiKey: '', hasKey: false }
  result.value = null
}

function patch(change: Partial<RoleForm>) {
  form.value = { ...form.value, ...change }
  result.value = null
}

function setQueue(on: boolean) {
  form.value = { ...form.value, oneAtATime: on }
}

async function test() {
  testing.value = true
  result.value = null
  try {
    const res = await ai.test(props.role, {
      provider: form.value.provider,
      baseUrl: form.value.baseUrl,
      model: form.value.model,
      apiKey: form.value.apiKey || undefined,
      oneAtATime: form.value.oneAtATime,
    })
    const r = res.results[0]
    const parts = [t('ai.testOk', { provider: r?.provider ?? res.provider })]
    if (r?.dims) parts.push(t('ai.testDims', { dims: r.dims }))
    if (r) parts.push(t('ai.testMillis', { ms: r.millis }))
    result.value = { ok: true, text: parts.join(' · ') }
  } catch (err) {
    result.value = { ok: false, text: errorMessage(err) || t('ai.testFailed') }
  } finally {
    testing.value = false
  }
}

const selectClass =
  'h-9 w-full rounded-lg border border-input bg-background px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20 disabled:opacity-50'
</script>

<template>
  <section class="flex flex-col rounded-xl border border-border bg-card p-5 shadow-xs" :aria-labelledby="id('title')" :data-testid="`ai-role-${role}`">
    <div class="flex items-start gap-3">
      <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><component :is="icon" class="size-4" /></div>
      <div class="min-w-0 flex-1">
        <h2 :id="id('title')" class="text-[15px] font-semibold tracking-tight">{{ title }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ body }}</p>
      </div>
    </div>

    <div class="mt-4 grid gap-3">
      <div class="grid gap-1.5">
        <Label :for="id('provider')">{{ t('ai.provider') }}</Label>
        <select
          :id="id('provider')"
          :value="form.provider"
          :disabled="disabled"
          :class="selectClass"
          @change="setProvider(($event.target as HTMLSelectElement).value as AIProvider)"
        >
          <option value="">{{ t('ai.providerNone') }}</option>
          <option value="ollama">{{ t('ai.providerOllama') }}</option>
          <option value="openai">{{ t('ai.providerOpenai') }}</option>
          <option v-if="allowAnthropic" value="anthropic">{{ t('ai.providerAnthropic') }}</option>
        </select>
        <p v-if="!allowAnthropic" class="text-xs text-muted-foreground">{{ t('ai.noAnthropicEmbed') }}</p>
      </div>

      <template v-if="form.provider">
        <div v-if="needsUrl" class="grid gap-1.5">
          <Label :for="id('url')">{{ t('ai.baseUrl') }}</Label>
          <Input :id="id('url')" :model-value="form.baseUrl" :disabled="disabled" autocomplete="off" @update:model-value="patch({ baseUrl: String($event ?? '') })" />
        </div>
        <div class="grid gap-1.5">
          <Label :for="id('model')">{{ t('ai.model') }}</Label>
          <Input
            :id="id('model')"
            :model-value="form.model"
            :disabled="disabled"
            :placeholder="modelPlaceholder"
            autocomplete="off"
            @update:model-value="patch({ model: String($event ?? '') })"
          />
        </div>
        <div v-if="needsKey" class="grid gap-1.5">
          <Label :for="id('key')">{{ t('ai.apiKey') }}</Label>
          <Input
            :id="id('key')"
            :model-value="form.apiKey"
            type="password"
            autocomplete="off"
            :disabled="disabled"
            :placeholder="form.hasKey ? t('ai.keySaved') : ''"
            @update:model-value="patch({ apiKey: String($event ?? '') })"
          />
        </div>
      </template>
    </div>

    <div class="mt-4 flex items-center justify-between gap-3 border-t border-border pt-4">
      <div>
        <div :id="id('queue-label')" class="text-sm font-medium">{{ t('ai.oneAtATime') }}</div>
        <p class="text-xs text-muted-foreground">{{ t('ai.oneAtATimeHint') }}</p>
      </div>
      <Switch
        :id="id('queue')"
        :model-value="form.oneAtATime"
        :aria-labelledby="id('queue-label')"
        :data-testid="`ai-${role}-queue`"
        @update:model-value="setQueue($event === true)"
      />
    </div>

    <div class="mt-4 flex flex-wrap items-center gap-3">
      <Button type="button" variant="outline" size="sm" :loading="testing" :disabled="disabled || !form.provider || !form.model" @click="test">{{ t('ai.test') }}</Button>
      <p v-if="result" class="flex min-w-0 items-center gap-1.5 text-xs" :class="result.ok ? 'text-success' : 'text-destructive'" role="status">
        <CheckCircle2 v-if="result.ok" class="size-3.5 shrink-0" />
        <XCircle v-else class="size-3.5 shrink-0" />
        <span class="min-w-0 break-words">{{ result.text }}</span>
      </p>
    </div>
  </section>
</template>
