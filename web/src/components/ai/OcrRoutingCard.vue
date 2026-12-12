<script setup lang="ts">
import { ArrowDown, ArrowUp, ScanText } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ocrEngines } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { moveRow, toChain, toRows, type ChainRow } from '@/lib/ocr-chain'
import { notifyError, notifySuccess } from '@/lib/notify'
import { queryClient } from '@/queries'
import { useOcrEngines } from '@/queries/smart'

const { t } = useI18n()
const cfg = useOcrEngines()

const rows = ref<ChainRow[]>([])
const minPct = ref(50)
const remoteUrl = ref('')
const visionPages = ref(6)
const token = ref('')
const clearToken = ref(false)
const busy = ref(false)

watch(
  cfg.data,
  (c) => {
    if (!c) return
    rows.value = toRows(c.engines)
    minPct.value = Math.round(c.minConfidence * 100)
    remoteUrl.value = c.remoteUrl
    visionPages.value = c.visionMaxPages
    token.value = ''
    clearToken.value = false
  },
  { immediate: true },
)

const remoteOn = computed(() => rows.value.some((r) => r.id === 'remote' && r.on))
const visionOn = computed(() => rows.value.some((r) => r.id === 'vision' && r.on))
const chainEmpty = computed(() => toChain(rows.value).length === 0)

function status(id: ChainRow['id']) {
  const a = cfg.data.value?.available[id]
  if (!a) return ''
  if (a.ok && !a.reason) return t('ocr.ready')
  return a.reason ?? t('ocr.unavailable')
}
const ready = (id: ChainRow['id']) => !!cfg.data.value?.available[id]?.ok

async function save() {
  busy.value = true
  try {
    const saved = await ocrEngines.save({
      engines: toChain(rows.value),
      minConfidence: Math.min(100, Math.max(0, minPct.value || 0)) / 100,
      remoteUrl: remoteUrl.value.trim(),
      visionMaxPages: Math.max(1, Number(visionPages.value) || 6),
      ...(clearToken.value ? { remoteToken: '' } : token.value ? { remoteToken: token.value } : {}),
    })
    queryClient.setQueryData(['smart', 'ocr-engines'], saved)
    notifySuccess(t('ocr.saved'))
  } catch (err) {
    notifyError(t('ocr.saveFailed'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="ocr-routing-title" data-testid="ocr-routing">
    <div class="flex items-start gap-3">
      <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><ScanText class="size-4" aria-hidden="true" /></div>
      <div class="min-w-0 flex-1">
        <h2 id="ocr-routing-title" class="text-[15px] font-semibold tracking-tight">{{ t('ocr.title') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('ocr.body') }}</p>
      </div>
    </div>

    <div v-if="cfg.isPending.value" class="mt-4 space-y-2" aria-busy="true"><Skeleton v-for="i in 3" :key="i" class="h-12" /></div>
    <p v-else-if="cfg.isError.value" class="mt-4 text-sm text-destructive" role="alert">{{ t('ocr.loadFailed') }}</p>

    <div v-else class="mt-4 grid gap-5">
      <ol class="grid gap-2" :aria-label="t('ocr.order')">
        <li v-for="(row, i) in rows" :key="row.id" class="flex items-center gap-3 rounded-lg border border-border px-3 py-2.5" :class="row.on ? 'bg-background' : 'bg-muted/30'" :data-testid="`ocr-row-${row.id}`">
          <Checkbox :model-value="row.on" :aria-label="t(`ocr.engine.${row.id}.name`)" @update:model-value="row.on = $event === true" />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-baseline gap-x-2">
              <span class="text-sm font-medium">{{ t(`ocr.engine.${row.id}.name`) }}</span>
              <span v-if="row.on" class="text-xs tabular-nums text-muted-foreground">{{ t('ocr.step', { n: rows.filter((r, j) => r.on && j <= i).length }) }}</span>
            </div>
            <p class="text-xs text-muted-foreground">{{ t(`ocr.engine.${row.id}.hint`) }}</p>
            <p class="mt-0.5 text-xs" :class="ready(row.id) ? 'text-success' : 'text-warning'" :data-testid="`ocr-status-${row.id}`">{{ status(row.id) }}</p>
          </div>
          <div class="flex shrink-0 gap-1">
            <Button variant="ghost" size="icon" :disabled="i === 0" :aria-label="t('ocr.moveUp', { engine: t(`ocr.engine.${row.id}.name`) })" @click="rows = moveRow(rows, i, -1)"><ArrowUp class="size-4" /></Button>
            <Button variant="ghost" size="icon" :disabled="i === rows.length - 1" :aria-label="t('ocr.moveDown', { engine: t(`ocr.engine.${row.id}.name`) })" @click="rows = moveRow(rows, i, 1)"><ArrowDown class="size-4" /></Button>
          </div>
        </li>
      </ol>
      <p v-if="chainEmpty" class="-mt-3 text-xs text-destructive" role="alert">{{ t('ocr.chainEmpty') }}</p>

      <div class="grid gap-1.5">
        <div class="flex items-baseline justify-between">
          <Label for="ocr-min">{{ t('ocr.minConfidence') }}</Label>
          <span class="text-sm font-medium tabular-nums" data-testid="ocr-min-value">{{ minPct }}%</span>
        </div>
        <input id="ocr-min" v-model.number="minPct" type="range" min="0" max="100" step="5" class="h-2 w-full cursor-pointer accent-primary" />
        <p class="text-xs text-muted-foreground">{{ t('ocr.minConfidenceHint') }}</p>
      </div>

      <div v-if="visionOn" class="grid gap-1.5 sm:max-w-xs">
        <Label for="ocr-pages">{{ t('ocr.visionPages') }}</Label>
        <Input id="ocr-pages" v-model="visionPages" type="number" min="1" max="30" class="w-24" />
        <p class="text-xs text-muted-foreground">{{ t('ocr.visionPagesHint') }}</p>
      </div>

      <div v-if="remoteOn || remoteUrl" class="grid gap-3 rounded-lg border border-border p-3">
        <div class="grid gap-1.5">
          <Label for="ocr-url">{{ t('ocr.remoteUrl') }}</Label>
          <Input id="ocr-url" v-model="remoteUrl" type="url" inputmode="url" placeholder="http://127.0.0.1:9000/ocr" autocomplete="off" />
        </div>
        <div class="grid gap-1.5">
          <Label for="ocr-token">{{ t('ocr.remoteToken') }}</Label>
          <Input id="ocr-token" v-model="token" type="password" autocomplete="new-password" :disabled="clearToken" :placeholder="cfg.data.value?.remoteTokenSet ? t('ocr.tokenStored') : ''" />
          <label v-if="cfg.data.value?.remoteTokenSet" class="inline-flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
            <Checkbox v-model="clearToken" :aria-label="t('ocr.removeToken')" />{{ t('ocr.removeToken') }}
          </label>
        </div>
        <p class="text-xs text-muted-foreground">{{ t('ocr.remoteHint') }}</p>
      </div>

      <p class="text-xs text-muted-foreground">{{ t('ocr.privacy') }}</p>
      <div>
        <Button :loading="busy" :disabled="chainEmpty" data-testid="ocr-save" @click="save">{{ t('ocr.save') }}</Button>
      </div>
    </div>
  </section>
</template>
