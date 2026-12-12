<script setup lang="ts">
import { Check, Copy, Scissors } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from '@/components/ui/Button.vue'
import { BASE_PATH } from '@/lib/base'
import { notify } from '@/lib/notify'

/** Install steps for the browser web clipper, shown under the API tokens. */
const { t } = useI18n()
const server = computed(() => `${typeof window !== 'undefined' ? window.location.origin : ''}${BASE_PATH}`)
const copied = ref(false)

async function copy() {
  await navigator.clipboard?.writeText(server.value)
  copied.value = true
  notify(t('toasts.copied'))
  setTimeout(() => (copied.value = false), 1500)
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-clipper" data-testid="clipper-help">
    <div class="flex items-start gap-3">
      <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Scissors class="size-4" /></div>
      <div class="min-w-0 flex-1">
        <h2 id="s-clipper" class="text-[15px] font-semibold tracking-tight">{{ t('capture.clipper.title') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('capture.clipper.body') }}</p>
      </div>
    </div>

    <div class="mt-4 grid gap-1.5">
      <div class="text-[13px] font-medium">{{ t('capture.clipper.serverUrl') }}</div>
      <div class="flex items-center gap-2">
        <code class="min-w-0 flex-1 truncate rounded-md bg-muted px-2 py-1.5 font-mono text-xs select-all" data-testid="clipper-url">{{ server }}</code>
        <Button size="sm" variant="outline" @click="copy"><component :is="copied ? Check : Copy" /> {{ t('document.copyText') }}</Button>
      </div>
    </div>

    <ol class="mt-4 list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
      <li>{{ t('capture.clipper.step1') }}</li>
      <li>{{ t('capture.clipper.step2') }}</li>
      <li>{{ t('capture.clipper.step3') }}</li>
      <li>{{ t('capture.clipper.step4') }}</li>
    </ol>
    <p class="mt-3 text-xs text-muted-foreground">{{ t('capture.clipper.scopeNote') }}</p>
  </section>
</template>
