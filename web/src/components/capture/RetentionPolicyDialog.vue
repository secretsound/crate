<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { PaperStatus, RetentionAction, RetentionBasis, RetentionPolicy } from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import { useDocumentTypeOptions } from '@/composables/usePickerOptions'
import { notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { ck } from '@/queries/capture'
import NativeSelect from './NativeSelect.vue'

/** Create or edit the retention rule of one Kind. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ policy?: RetentionPolicy | null }>()
const { t } = useI18n()
const kinds = useDocumentTypeOptions()

const kindId = ref('')
const years = ref(7)
const basis = ref<RetentionBasis>('documentDate')
const action = ref<RetentionAction>('review')
const paper = ref<PaperStatus | ''>('')
const note = ref('')
const busy = ref(false)

watch(open, (o) => {
  if (!o) return
  const p = props.policy
  kindId.value = p?.kindId ?? ''
  years.value = p?.keepYears ?? 7
  basis.value = p?.basis ?? 'documentDate'
  action.value = p?.action ?? 'review'
  paper.value = p?.paperDefault ?? ''
  note.value = p?.note ?? ''
})

const kindOptions = computed(() => [{ value: '', label: t('capture.retention.pickKind') }, ...kinds.value.map((k) => ({ value: k.id, label: k.label }))])
const basisOptions = computed(() => (['documentDate', 'added'] as const).map((b) => ({ value: b, label: t(`capture.retention.basis.${b}`) })))
const actionOptions = computed(() => (['trash', 'review', 'notify'] as const).map((a) => ({ value: a, label: t(`capture.retention.action.${a}`) })))
const paperOptions = computed(() => [
  { value: '' as const, label: t('capture.retention.noDefault') },
  ...(['shred_ok', 'keep_original', 'unknown'] as const).map((p) => ({ value: p, label: t(`capture.paper.${p}`) })),
])

async function save() {
  if (!kindId.value) return
  busy.value = true
  try {
    await api.retention.putPolicy(kindId.value, {
      keepYears: Number(years.value),
      basis: basis.value,
      action: action.value,
      paperDefault: paper.value,
      note: note.value.trim(),
    })
    await queryClient.invalidateQueries({ queryKey: ck.retention })
    open.value = false
  } catch (err) {
    notifyError(t('capture.retention.saveFailed'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="policy ? t('capture.retention.editRule') : t('capture.retention.newRule')" :description="t('capture.retention.ruleBody')" size="md">
    <form id="retention-form" class="flex flex-col gap-4" @submit.prevent="save">
      <div class="flex flex-col gap-1.5">
        <Label for="ret-kind">{{ t('terms.kind') }}</Label>
        <NativeSelect id="ret-kind" v-model="kindId" :options="kindOptions" :disabled="!!policy" />
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="ret-years">{{ t('capture.retention.keepYears') }}</Label>
          <Input id="ret-years" v-model.number="years" type="number" min="0" max="100" required />
          <p class="text-xs text-muted-foreground">{{ t('capture.retention.zeroHint') }}</p>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="ret-basis">{{ t('capture.retention.countFrom') }}</Label>
          <NativeSelect id="ret-basis" v-model="basis" :options="basisOptions" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="ret-action">{{ t('capture.retention.thenDo') }}</Label>
          <NativeSelect id="ret-action" v-model="action" :options="actionOptions" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="ret-paper">{{ t('capture.retention.paperDefault') }}</Label>
          <NativeSelect id="ret-paper" v-model="paper" :options="paperOptions" />
        </div>
      </div>
      <div class="flex flex-col gap-1.5">
        <Label for="ret-note">{{ t('capture.retention.note') }}</Label>
        <Input id="ret-note" v-model="note" maxlength="200" />
      </div>
      <p v-if="action === 'trash'" class="text-xs text-muted-foreground">{{ t('capture.retention.trashHint') }}</p>
    </form>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button type="submit" form="retention-form" :loading="busy" :disabled="!kindId">{{ t('common.save') }}</Button>
    </template>
  </Dialog>
</template>
