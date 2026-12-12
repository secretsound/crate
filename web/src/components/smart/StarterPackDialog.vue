<script setup lang="ts">
import { Check } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { starterPacks, type StarterPackItem } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { cn } from '@/lib/utils'
import { queryClient } from '@/queries'
import { useStarterPackPreview, useStarterPacks } from '@/queries/smart'

const open = defineModel<boolean>('open', { default: false })
const { t } = useI18n()

const packs = useStarterPacks(open)
const chosen = ref<string>()
watch(open, (o) => {
  if (o) chosen.value = undefined
})
const preview = useStarterPackPreview(chosen)
const appliedIds = computed(() => packs.data.value?.applied ?? [])

const sections = computed(() => {
  const p = preview.data.value
  if (!p) return []
  return [
    { id: 'folders', items: p.folders },
    { id: 'kinds', items: p.kinds },
    { id: 'fields', items: p.fields },
    { id: 'tags', items: p.tags },
  ] as { id: 'folders' | 'kinds' | 'fields' | 'tags'; items: StarterPackItem[] }[]
})
const nothingNew = computed(() => !!preview.data.value && preview.data.value.new === 0)

const applying = ref(false)
async function apply() {
  if (!chosen.value) return
  applying.value = true
  try {
    const res = await starterPacks.apply(chosen.value)
    const created = Object.values(res.results).reduce((n, r) => n + r.created, 0)
    notifySuccess(t('smart.packs.applied', { n: created }))
    open.value = false
    await queryClient.invalidateQueries()
  } catch (err) {
    notifyError(t('smart.packs.failed'), err)
  } finally {
    applying.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('smart.packs.title')" :description="t('smart.packs.hint')" size="lg">
    <div class="space-y-4" data-testid="starter-packs">
      <div v-if="packs.isPending.value" class="space-y-2"><Skeleton v-for="i in 3" :key="i" class="h-14" /></div>
      <p v-else-if="packs.isError.value" class="text-sm text-destructive" role="alert">{{ t('smart.packs.loadFailed') }}</p>
      <ul v-else class="grid gap-2 sm:grid-cols-3" role="radiogroup" :aria-label="t('smart.packs.title')">
        <li v-for="p in packs.data.value?.items ?? []" :key="p.id">
          <button
            type="button"
            role="radio"
            :aria-checked="chosen === p.id"
            :data-testid="`pack-${p.id}`"
            :class="cn('flex h-full w-full flex-col gap-1 rounded-lg border p-3 text-left transition-colors hover:bg-hover', chosen === p.id ? 'border-primary bg-primary/5 ring-1 ring-primary' : 'border-border')"
            @click="chosen = p.id"
          >
            <span class="flex items-center justify-between gap-2 text-sm font-medium">
              {{ p.name }}
              <span v-if="appliedIds.includes(p.id)" class="inline-flex items-center gap-1 text-xs font-normal text-success"><Check class="size-3" />{{ t('smart.packs.appliedBefore') }}</span>
            </span>
            <span class="text-xs text-muted-foreground">{{ p.description }}</span>
          </button>
        </li>
      </ul>

      <div v-if="chosen" data-testid="pack-preview">
        <div v-if="preview.isPending.value" class="space-y-2"><Skeleton v-for="i in 4" :key="i" class="h-6" /></div>
        <template v-else-if="preview.data.value">
          <p class="mb-3 text-sm">{{ t('smart.packs.summary', { n: preview.data.value.new, existing: preview.data.value.existing }) }}</p>
          <div class="grid gap-3 sm:grid-cols-2">
            <section v-for="s in sections" :key="s.id" class="rounded-lg border border-border p-3">
              <h3 class="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">{{ t(`smart.packs.${s.id}`) }} ({{ s.items.length }})</h3>
              <ul class="max-h-40 space-y-0.5 overflow-y-auto text-[13px] scrollbar-thin">
                <li v-for="it in s.items" :key="it.name" :class="cn('flex items-center justify-between gap-2', it.exists && 'text-muted-foreground')">
                  <span class="truncate">{{ it.name }}</span>
                  <span v-if="it.exists" class="shrink-0 text-[11px]">{{ t('smart.packs.exists') }}</span>
                </li>
              </ul>
            </section>
          </div>
          <p class="mt-3 text-xs text-muted-foreground">{{ t('smart.packs.additive') }}</p>
        </template>
      </div>
    </div>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button :disabled="!chosen || !preview.data.value || nothingNew" :loading="applying" data-testid="pack-apply" @click="apply">{{ t('smart.packs.apply') }}</Button>
    </template>
  </Dialog>
</template>
