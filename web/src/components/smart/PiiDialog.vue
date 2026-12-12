<script setup lang="ts">
import { EyeOff } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { pii, type PiiFinding, type PiiReport } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { countByKind, redactRegions } from '@/lib/pii'
import { queryClient } from '@/queries'

const props = defineProps<{ docId: string; report?: PiiReport; loading?: boolean; failed?: boolean }>()
const open = defineModel<boolean>('open', { default: false })
/** Blur the findings in the preview. Not stored on the document. */
const mask = defineModel<boolean>('mask', { default: false })
const { t } = useI18n()

const findings = computed<PiiFinding[]>(() => props.report?.findings ?? [])
const positioned = computed(() => props.report?.mode === 'boxes')
const counts = computed(() => countByKind(findings.value))

// Which findings to redact; everything with a position starts selected.
const chosen = ref<Set<number>>(new Set())
watch(
  findings,
  (list) => {
    chosen.value = new Set(list.flatMap((f, i) => (f.page > 0 ? [i] : [])))
  },
  { immediate: true },
)
function toggle(i: number, on: boolean | 'indeterminate') {
  const next = new Set(chosen.value)
  if (on === true) next.add(i)
  else next.delete(i)
  chosen.value = next
}

const regions = computed(() => redactRegions(findings.value.filter((_, i) => chosen.value.has(i))))
const canRedact = computed(() => !!props.report?.redactable && positioned.value && regions.value.length > 0)

const confirming = ref(false)
const running = ref(false)
async function redact() {
  running.value = true
  try {
    await pii.redact(props.docId, regions.value)
    confirming.value = false
    open.value = false
    notifySuccess(t('smart.pii.redacted'))
    await queryClient.invalidateQueries({ queryKey: ['documents'] })
  } catch (err) {
    notifyError(t('smart.pii.redactFailed'), err)
  } finally {
    running.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('smart.pii.title')" :description="t('smart.pii.hint')" size="lg">
    <div class="space-y-4" data-testid="pii-dialog">
      <div v-if="loading" class="space-y-2">
        <Skeleton v-for="i in 4" :key="i" class="h-8" />
      </div>
      <p v-else-if="failed" class="text-sm text-destructive" role="alert">{{ t('smart.pii.failed') }}</p>
      <p v-else-if="!findings.length" class="text-sm text-muted-foreground" data-testid="pii-none">{{ t('smart.pii.none') }}</p>
      <template v-else>
        <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground" data-testid="pii-counts">
          <span v-for="c in counts" :key="c.kind">{{ t(`smart.pii.kinds.${c.kind}`) }}: <b class="font-semibold text-foreground">{{ c.n }}</b></span>
        </div>

        <label v-if="positioned" class="flex items-start justify-between gap-4 rounded-lg border border-border px-3 py-2.5">
          <span class="min-w-0">
            <span class="block text-sm font-medium">{{ t('smart.pii.mask') }}</span>
            <span class="block text-xs text-muted-foreground">{{ t('smart.pii.maskHint') }}</span>
          </span>
          <Switch v-model="mask" data-testid="pii-mask-toggle" />
        </label>
        <p v-else class="rounded-lg bg-muted px-3 py-2 text-xs text-muted-foreground" data-testid="pii-text-only">{{ t('smart.pii.textOnly') }}</p>

        <ul class="divide-y divide-border rounded-lg border border-border" :aria-label="t('smart.pii.findings')">
          <li v-for="(f, i) in findings" :key="i" class="flex items-center gap-3 px-3 py-2 text-sm">
            <Checkbox
              v-if="positioned"
              :model-value="chosen.has(i)"
              :disabled="f.page < 1"
              :aria-label="t('smart.pii.select', { kind: t(`smart.pii.kinds.${f.kind}`) })"
              @update:model-value="toggle(i, $event)"
            />
            <span class="w-28 shrink-0 text-muted-foreground">{{ t(`smart.pii.kinds.${f.kind}`) }}</span>
            <span class="min-w-0 flex-1 truncate font-mono text-[13px] tabular">{{ f.preview }}</span>
            <span v-if="f.page > 0" class="shrink-0 text-xs text-muted-foreground">{{ t('smart.pii.page', { n: f.page }) }}</span>
          </li>
        </ul>

        <div v-if="positioned" class="rounded-lg border border-border px-3 py-3">
          <p class="text-sm font-medium">{{ t('smart.pii.redactTitle') }}</p>
          <p class="mt-1 text-xs text-muted-foreground">{{ t('smart.pii.redactBody') }}</p>
          <p v-if="!report?.redactable" class="mt-2 text-xs text-warning" data-testid="pii-no-redact">{{ t('smart.pii.noRedact') }}</p>
          <Button class="mt-3" variant="destructive" size="sm" :disabled="!canRedact" data-testid="pii-redact" @click="confirming = true">
            <EyeOff /> {{ t('smart.pii.redactAction', { n: chosen.size }) }}
          </Button>
        </div>
      </template>
    </div>
  </Dialog>

  <Dialog v-model:open="confirming" :title="t('smart.pii.confirmTitle')" :description="t('smart.pii.confirmBody')" size="sm">
    <template #footer>
      <Button variant="ghost" :disabled="running" @click="confirming = false">{{ t('common.cancel') }}</Button>
      <Button variant="destructive" :loading="running" data-testid="pii-confirm" @click="redact">{{ t('smart.pii.confirmAction') }}</Button>
    </template>
    <p class="text-sm text-muted-foreground">{{ t('smart.pii.confirmNote', { n: regions.length }) }}</p>
  </Dialog>
</template>
