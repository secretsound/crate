<script setup lang="ts">
import { Mic } from '@lucide/vue'
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { voiceSettings } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { queryClient } from '@/queries'
import { useVoiceSettings } from '@/queries/smart'

const { t } = useI18n()
const cfg = useVoiceSettings()

const baseUrl = ref('')
const model = ref('')
const language = ref('')
const apiKey = ref('')
const clearKey = ref(false)
const busy = ref(false)

watch(
  cfg.data,
  (c) => {
    if (!c) return
    baseUrl.value = c.baseUrl
    model.value = c.model
    language.value = c.language
    apiKey.value = ''
    clearKey.value = false
  },
  { immediate: true },
)

async function save() {
  busy.value = true
  try {
    const saved = await voiceSettings.save({
      baseUrl: baseUrl.value.trim(),
      model: model.value.trim(),
      language: language.value.trim(),
      ...(clearKey.value ? { apiKey: '' } : apiKey.value ? { apiKey: apiKey.value } : {}),
    })
    queryClient.setQueryData(['smart', 'voice-settings'], saved)
    notifySuccess(t('voice.saved'))
  } catch (err) {
    notifyError(t('voice.saveFailed'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="voice-title" data-testid="voice-memos">
    <div class="flex items-start gap-3">
      <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Mic class="size-4" aria-hidden="true" /></div>
      <div class="min-w-0 flex-1">
        <h2 id="voice-title" class="text-[15px] font-semibold tracking-tight">{{ t('voice.title') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('voice.body') }}</p>
      </div>
    </div>

    <div v-if="cfg.isPending.value" class="mt-4 space-y-2" aria-busy="true"><Skeleton class="h-9" /><Skeleton class="h-9" /></div>
    <p v-else-if="cfg.isError.value" class="mt-4 text-sm text-destructive" role="alert">{{ t('voice.loadFailed') }}</p>

    <div v-else class="mt-4 grid gap-4">
      <p class="text-sm" :class="cfg.data.value?.configured ? 'text-success' : 'text-muted-foreground'" data-testid="voice-status">
        {{ cfg.data.value?.configured ? t('voice.on') : t('voice.off') }}
      </p>
      <p v-if="cfg.data.value?.blocked" class="-mt-2 text-sm text-warning" role="alert" data-testid="voice-blocked">{{ cfg.data.value.blocked }}</p>
      <div class="grid gap-1.5">
        <Label for="voice-url">{{ t('voice.url') }}</Label>
        <Input id="voice-url" v-model="baseUrl" type="url" inputmode="url" placeholder="http://127.0.0.1:8000/v1" autocomplete="off" />
        <p class="text-xs text-muted-foreground">{{ t('voice.urlHint') }}</p>
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="grid gap-1.5">
          <Label for="voice-model">{{ t('voice.model') }}</Label>
          <Input id="voice-model" v-model="model" placeholder="whisper-1" autocomplete="off" />
        </div>
        <div class="grid gap-1.5">
          <Label for="voice-lang">{{ t('voice.language') }}</Label>
          <Input id="voice-lang" v-model="language" placeholder="en" maxlength="8" autocomplete="off" />
          <p class="text-xs text-muted-foreground">{{ t('voice.languageHint') }}</p>
        </div>
      </div>
      <div class="grid gap-1.5">
        <Label for="voice-key">{{ t('voice.key') }}</Label>
        <Input id="voice-key" v-model="apiKey" type="password" autocomplete="new-password" :disabled="clearKey" :placeholder="cfg.data.value?.hasKey ? t('voice.keyStored') : ''" />
        <label v-if="cfg.data.value?.hasKey" class="inline-flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
          <Checkbox v-model="clearKey" :aria-label="t('voice.removeKey')" />{{ t('voice.removeKey') }}
        </label>
      </div>
      <p class="text-xs text-muted-foreground">{{ t('voice.privacy') }}</p>
      <div><Button :loading="busy" data-testid="voice-save" @click="save">{{ t('voice.save') }}</Button></div>
    </div>
  </section>
</template>
