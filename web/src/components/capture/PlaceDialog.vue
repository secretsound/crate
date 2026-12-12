<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { PaperStatus } from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Label from '@/components/ui/Label.vue'
import { errorMessage, notify } from '@/lib/notify'
import { invalidateDocumentData } from '@/queries/cache'
import { queryClient } from '@/queries/client'
import { ck } from '@/queries/capture'
import { useUi } from '@/stores/ui'
import LocationInput from './LocationInput.vue'
import NativeSelect from './NativeSelect.vue'

/** Bulk "Location and paper status": where the paper is kept and whether it may be shredded. */
const { t } = useI18n()
const ui = useUi()
const open = ref(false)
const location = ref('')
const clearLocation = ref(false)
const paper = ref<PaperStatus | 'keep' | 'follow'>('keep')
const error = ref('')
const busy = ref(false)
const count = computed(() => ui.placeRequest?.ids.length ?? 0)

const paperOptions = computed(() => [
  { value: 'keep' as const, label: t('capture.bulk.leave') },
  { value: 'follow' as const, label: t('capture.bulk.followKind') },
  { value: 'shred_ok' as const, label: t('capture.paper.shred_ok') },
  { value: 'keep_original' as const, label: t('capture.paper.keep_original') },
  { value: 'unknown' as const, label: t('capture.paper.unknown') },
])
const dirty = computed(() => !!location.value.trim() || clearLocation.value || paper.value !== 'keep')

watch(
  () => ui.placeRequest,
  (r) => {
    if (!r) return
    location.value = ''
    clearLocation.value = false
    paper.value = 'keep'
    error.value = ''
    open.value = true
  },
)
watch(open, (o) => {
  if (!o) ui.placeRequest = null
})

async function apply() {
  const req = ui.placeRequest
  if (!req || !dirty.value) return
  busy.value = true
  error.value = ''
  try {
    if (location.value.trim() || clearLocation.value) {
      await api.documents.bulk({ ids: req.ids, action: 'setLocation', location: clearLocation.value ? '' : location.value.trim() })
    }
    if (paper.value !== 'keep') {
      await api.documents.bulk({ ids: req.ids, action: 'setPaperStatus', paperStatus: paper.value === 'follow' ? '' : paper.value })
    }
    await invalidateDocumentData(queryClient)
    await queryClient.invalidateQueries({ queryKey: ck.locations })
    notify(t('toasts.updated'))
    req.onDone?.()
    open.value = false
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('capture.bulk.title')" :description="t('dialogs.appliesTo', { count }, count)" size="sm">
    <div class="grid gap-4">
      <div v-if="error" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">{{ error }}</div>
      <div class="grid gap-1.5">
        <Label for="place-location">{{ t('capture.location.label') }}</Label>
        <LocationInput id="place-location" v-model="location" :placeholder="t('capture.bulk.leave')" @update:model-value="clearLocation = false" />
        <button
          type="button"
          class="self-start rounded text-xs text-muted-foreground underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          @click="(clearLocation = true), (location = '')"
        >
          {{ clearLocation ? t('capture.bulk.willClear') : t('capture.bulk.clearLocation') }}
        </button>
      </div>
      <div class="grid gap-1.5">
        <Label for="place-paper">{{ t('capture.paper.label') }}</Label>
        <NativeSelect id="place-paper" v-model="paper" :options="paperOptions" />
      </div>
    </div>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button :loading="busy" :disabled="!dirty" data-testid="place-apply" @click="apply">{{ t('dialogs.apply') }}</Button>
    </template>
  </Dialog>
</template>
