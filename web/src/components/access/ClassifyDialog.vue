<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Sensitivity } from '@/api'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Label from '@/components/ui/Label.vue'
import { spaceLabel } from '@/composables/useActiveSpace'
import { errorMessage, notify } from '@/lib/notify'
import { withReauth } from '@/lib/reauth'
import { invalidateDocumentData } from '@/queries/cache'
import { queryClient } from '@/queries/client'
import { useSpaces } from '@/queries/access'
import { useAccessUi } from '@/stores/access'

/** Bulk "Sensitivity and space" dialog: classifies and files the selected documents. */
const { t } = useI18n()
const ui = useAccessUi()
const spaces = useSpaces()
const open = ref(false)
const sensitivity = ref<Sensitivity | ''>('')
const spaceId = ref('')
const error = ref('')
const busy = ref(false)
const levels: Sensitivity[] = ['normal', 'sensitive', 'secret']
const count = computed(() => ui.classifyRequest?.ids.length ?? 0)
const spaceOptions = computed(() => spaces.data.value?.items ?? [])

watch(
  () => ui.classifyRequest,
  (r) => {
    if (!r) return
    sensitivity.value = ''
    spaceId.value = ''
    error.value = ''
    open.value = true
  },
)
watch(open, (o) => {
  if (!o) ui.classifyRequest = null
})

async function apply() {
  const req = ui.classifyRequest
  if (!req || (!sensitivity.value && !spaceId.value)) return
  busy.value = true
  error.value = ''
  try {
    if (sensitivity.value) {
      const level = sensitivity.value
      await withReauth(() => api.documents.bulk({ ids: req.ids, action: 'setSensitivity', sensitivity: level }))
    }
    if (spaceId.value) {
      const id = spaceId.value
      await withReauth(() => api.documents.bulk({ ids: req.ids, action: 'setSpace', spaceId: id }))
    }
    await invalidateDocumentData(queryClient)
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
  <Dialog v-model:open="open" :title="t('access.classify.title')" :description="t('dialogs.appliesTo', { count }, count)" size="sm">
    <div class="grid gap-4">
      <div v-if="error" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">{{ error }}</div>
      <div class="grid gap-1.5">
        <Label for="classify-level">{{ t('access.sensitivity.label') }}</Label>
        <select id="classify-level" v-model="sensitivity" class="h-9 rounded-lg border border-input bg-background px-3 text-sm" data-testid="classify-level">
          <option value="">{{ t('access.classify.keep') }}</option>
          <option v-for="l in levels" :key="l" :value="l">{{ t(`access.sensitivity.${l}`) }}</option>
        </select>
        <p v-if="sensitivity" class="text-xs text-muted-foreground">{{ t(`access.sensitivity.${sensitivity}Hint`) }}</p>
      </div>
      <div class="grid gap-1.5">
        <Label for="classify-space">{{ t('access.spaces.space') }}</Label>
        <select id="classify-space" v-model="spaceId" class="h-9 rounded-lg border border-input bg-background px-3 text-sm" data-testid="classify-space">
          <option value="">{{ t('access.classify.keep') }}</option>
          <option v-for="s in spaceOptions" :key="s.id" :value="s.id">{{ spaceLabel(s, t) }}</option>
        </select>
      </div>
    </div>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button :loading="busy" :disabled="!sensitivity && !spaceId" data-testid="classify-apply" @click="apply">{{ t('dialogs.apply') }}</Button>
    </template>
  </Dialog>
</template>
