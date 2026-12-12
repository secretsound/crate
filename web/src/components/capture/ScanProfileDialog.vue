<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { NetworkScanner, ScanProfile, ScanProfileWrite } from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { normalizeProfile, profileChoices, type ScanColor, type ScanFormat, type ScanSource } from '@/lib/scan'
import { notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { ck } from '@/queries/capture'
import DestinationFields, { type Destination } from './DestinationFields.vue'
import NativeSelect from './NativeSelect.vue'

/** Create or edit a saved scan profile of a scanner. */
const open = defineModel<boolean>('open', { default: false })
const props = defineProps<{ scanner: NetworkScanner; profile?: ScanProfile | null }>()
const { t } = useI18n()

const name = ref('')
const source = ref<ScanSource>('flatbed')
const duplex = ref(false)
const dpi = ref(300)
const colorMode = ref<ScanColor>('color')
const format = ref<ScanFormat>('pdf')
const dest = ref<Destination>({ folderId: null, documentTypeId: null, tagIds: [], entityIds: [] })
const busy = ref(false)

const choices = computed(() => profileChoices(props.scanner.capabilities, source.value))

watch(open, (o) => {
  if (!o) return
  const p = props.profile
  const caps = props.scanner.capabilities
  const start: ScanProfileWrite = p
    ? { ...p }
    : {
        scannerId: props.scanner.id,
        name: '',
        source: caps?.platen || !caps?.feeder ? 'flatbed' : 'adf',
        duplex: false,
        dpi: 300,
        colorMode: 'color',
        format: 'pdf',
        folderId: null,
        documentTypeId: null,
        tagIds: [],
        entityIds: [],
      }
  const fixed = normalizeProfile(start, caps)
  name.value = start.name
  source.value = fixed.source
  duplex.value = fixed.duplex
  dpi.value = fixed.dpi
  colorMode.value = fixed.colorMode
  format.value = fixed.format
  dest.value = { folderId: start.folderId, documentTypeId: start.documentTypeId, tagIds: [...start.tagIds], entityIds: [...start.entityIds] }
})

// Changing the source keeps the other settings valid for it.
watch(source, () => {
  const fixed = normalizeProfile(
    { source: source.value, duplex: duplex.value, dpi: dpi.value, colorMode: colorMode.value, format: format.value },
    props.scanner.capabilities,
  )
  duplex.value = fixed.duplex
  dpi.value = fixed.dpi
  colorMode.value = fixed.colorMode
  format.value = fixed.format
})

const sourceOptions = computed(() => {
  const list: { value: ScanSource; label: string }[] = []
  if (choices.value.hasFlatbed || !choices.value.hasFeeder) list.push({ value: 'flatbed', label: t('capture.profile.flatbed') })
  if (choices.value.hasFeeder || list.length === 0) list.push({ value: 'adf', label: t('capture.profile.adf') })
  return list
})
const dpiOptions = computed(() => choices.value.resolutions.map((n) => ({ value: n, label: `${n} dpi` })))
const colorOptions = computed(() => choices.value.colors.map((c) => ({ value: c, label: t(`capture.profile.colors.${c}`) })))
const formatOptions = computed(() => choices.value.formats.map((f) => ({ value: f, label: f.toUpperCase() })))

async function save() {
  busy.value = true
  const body: ScanProfileWrite = {
    scannerId: props.scanner.id,
    name: name.value.trim(),
    source: source.value,
    duplex: source.value === 'adf' && duplex.value,
    dpi: dpi.value,
    colorMode: colorMode.value,
    format: format.value,
    folderId: dest.value.folderId,
    documentTypeId: dest.value.documentTypeId,
    tagIds: dest.value.tagIds,
    entityIds: dest.value.entityIds,
  }
  try {
    if (props.profile) await api.scanners.updateProfile(props.profile.id, body)
    else await api.scanners.createProfile(body)
    await queryClient.invalidateQueries({ queryKey: ck.scanners })
    open.value = false
  } catch (err) {
    notifyError(t('capture.profile.saveFailed'), err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog
    v-model:open="open"
    :title="profile ? t('capture.profile.editTitle') : t('capture.profile.newTitle')"
    :description="t('capture.profile.body', { scanner: scanner.name })"
    size="lg"
  >
    <form id="scan-profile-form" class="flex flex-col gap-4" @submit.prevent="save">
      <div class="flex flex-col gap-1.5">
        <Label for="sp-name">{{ t('capture.profile.name') }}</Label>
        <Input id="sp-name" v-model="name" required maxlength="80" :placeholder="t('capture.profile.namePlaceholder')" />
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="sp-source">{{ t('capture.profile.source') }}</Label>
          <NativeSelect id="sp-source" v-model="source" :options="sourceOptions" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="sp-dpi">{{ t('capture.profile.resolution') }}</Label>
          <NativeSelect id="sp-dpi" v-model="dpi" :options="dpiOptions" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="sp-color">{{ t('capture.profile.color') }}</Label>
          <NativeSelect id="sp-color" v-model="colorMode" :options="colorOptions" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="sp-format">{{ t('capture.profile.format') }}</Label>
          <NativeSelect id="sp-format" v-model="format" :options="formatOptions" />
        </div>
      </div>
      <div v-if="source === 'adf'" class="flex items-start justify-between gap-4 rounded-lg border border-border p-3">
        <div>
          <Label for="sp-duplex">{{ t('capture.profile.duplex') }}</Label>
          <p class="mt-1 text-xs text-muted-foreground">
            {{ choices.nativeDuplex ? t('capture.profile.duplexNative') : t('capture.profile.duplexManual') }}
          </p>
        </div>
        <Switch id="sp-duplex" v-model="duplex" :aria-label="t('capture.profile.duplex')" />
      </div>
      <div>
        <h3 class="mb-2 text-[13px] font-semibold">{{ t('capture.profile.destination') }}</h3>
        <DestinationFields v-model="dest" id-prefix="sp" />
      </div>
    </form>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button type="submit" form="scan-profile-form" :loading="busy">{{ t('common.save') }}</Button>
    </template>
  </Dialog>
</template>
