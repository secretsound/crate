<script setup lang="ts">
import { Check, Copy, Plug } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import PageHeader from '@/components/common/PageHeader.vue'
import ClipperHelpCard from '@/components/capture/ClipperHelpCard.vue'
import TokensPanel from '@/components/tokens/TokensPanel.vue'
import Button from '@/components/ui/Button.vue'
import { BASE_PATH } from '@/lib/base'
import { notify } from '@/lib/notify'

const { t } = useI18n()
const mcpUrl = computed(() => `${typeof window !== 'undefined' ? window.location.origin : ''}${BASE_PATH}/mcp`)
const config = computed(() =>
  JSON.stringify({ mcpServers: { crate: { type: 'http', url: mcpUrl.value, headers: { Authorization: 'Bearer crate_…' } } } }, null, 2),
)
const copied = ref(false)

async function copy(text: string) {
  await navigator.clipboard?.writeText(text)
  copied.value = true
  notify(t('toasts.copied'))
  setTimeout(() => (copied.value = false), 1500)
}
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('tokens.title')" :subtitle="t('tokens.subtitle')" />

    <div class="flex flex-col gap-6">
      <TokensPanel />

      <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-mcp" data-testid="mcp-help">
        <div class="flex items-start gap-3">
          <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Plug class="size-4" /></div>
          <div class="min-w-0 flex-1">
            <h2 id="s-mcp" class="text-[15px] font-semibold tracking-tight">{{ t('tokens.mcpTitle') }}</h2>
            <p class="mt-0.5 text-sm text-muted-foreground">{{ t('tokens.mcpBody') }}</p>
          </div>
        </div>

        <div class="mt-4 grid gap-1.5">
          <div class="text-[13px] font-medium">{{ t('tokens.mcpUrl') }}</div>
          <div class="flex items-center gap-2">
            <code class="min-w-0 flex-1 truncate rounded-md bg-muted px-2 py-1.5 font-mono text-xs select-all" data-testid="mcp-url">{{ mcpUrl }}</code>
            <Button size="sm" variant="outline" @click="copy(mcpUrl)"><component :is="copied ? Check : Copy" /> {{ t('document.copyText') }}</Button>
          </div>
        </div>

        <ol class="mt-4 list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
          <li>{{ t('tokens.mcpStep1') }}</li>
          <li>{{ t('tokens.mcpStep2') }}</li>
          <li>{{ t('tokens.mcpStep3') }}</li>
        </ol>
        <pre class="mt-3 overflow-x-auto rounded-lg bg-muted p-3 font-mono text-xs leading-relaxed">{{ config }}</pre>
        <p class="mt-3 text-xs text-muted-foreground">{{ t('tokens.mcpScopeNote') }}</p>
      </section>

      <ClipperHelpCard />
    </div>
  </div>
</template>
