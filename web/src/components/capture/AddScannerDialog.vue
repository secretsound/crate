<script setup lang="ts">
import { Radar, ScanSearch } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { FoundScanner, ScannerCapabilities } from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { suggestScannerAddress } from '@/lib/scan'
import { errorMessage, notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { ck } from '@/queries/capture'
import CapabilityChips from './CapabilityChips.vue'

/** Add a network scanner by address, optionally picking one found by mDNS. */
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ added: [id: string] }>()
const { t } = useI18n()

const address = ref('')
const name = ref('')
const caps = ref<ScannerCapabilities | null>(null)
const checking = ref(false)
const checkError = ref('')
const saving = ref(false)
const searching = ref(false)
const found = ref<FoundScanner[]>([])
const searched = ref(false)
const discoverNote = ref('')

watch(open, (o) => {
  if (o) {
    address.value = ''
    name.value = ''
    caps.value = null
    checkError.value = ''
    found.value = []
    searched.value = false
    discoverNote.value = ''
  }
})
watch(address, () => {
  caps.value = null
  checkError.value = ''
})

const normalized = computed(() => suggestScannerAddress(address.value))

async function search() {
  searching.value = true
  discoverNote.value = ''
  try {
    const res = await api.scanners.discover(3)
    found.value = res.items
    discoverNote.value = res.error ?? ''
  } catch (err) {
    discoverNote.value = errorMessage(err)
  } finally {
    searching.value = false
    searched.value = true
  }
}

function pick(f: FoundScanner) {
  address.value = f.address
  if (!name.value) name.value = f.name
  void check()
}

async function check() {
  if (!normalized.value) return
  checking.value = true
  checkError.value = ''
  caps.value = null
  try {
    const res = await api.scanners.probe(normalized.value)
    caps.value = res.capabilities
    if (!name.value) name.value = res.capabilities.makeAndModel
  } catch (err) {
    checkError.value = errorMessage(err)
  } finally {
    checking.value = false
  }
}

async function save() {
  if (!normalized.value) return
  saving.value = true
  try {
    const created = await api.scanners.create({ name: name.value.trim() || undefined, address: normalized.value })
    await queryClient.invalidateQueries({ queryKey: ck.scanners })
    emit('added', created.id)
    open.value = false
  } catch (err) {
    notifyError(t('capture.add.failed'), err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('capture.add.title')" :description="t('capture.add.body')" size="lg">
    <form id="add-scanner-form" class="flex flex-col gap-4" @submit.prevent="save">
      <div class="flex flex-col gap-1.5">
        <Label for="add-scanner-address">{{ t('capture.add.address') }}</Label>
        <div class="flex gap-2">
          <Input
            id="add-scanner-address"
            v-model="address"
            class="font-mono text-xs"
            inputmode="url"
            autocomplete="off"
            :placeholder="t('capture.add.addressPlaceholder')"
            @keydown.enter.prevent="check"
          />
          <Button type="button" variant="outline" class="shrink-0" :loading="checking" :disabled="!normalized" @click="check">
            <ScanSearch /> {{ t('capture.add.check') }}
          </Button>
        </div>
        <p class="text-xs text-muted-foreground">{{ t('capture.add.addressHint') }}</p>
      </div>

      <p v-if="checkError" class="rounded-lg border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm text-destructive" role="alert">
        {{ t('capture.add.unreachable') }} {{ checkError }}
      </p>
      <div v-if="caps" class="rounded-lg border border-border bg-surface px-3 py-2.5" data-testid="scanner-probe">
        <p class="text-sm font-medium">{{ caps.makeAndModel }}</p>
        <CapabilityChips :caps="caps" class="mt-1.5" />
      </div>

      <div class="flex flex-col gap-1.5">
        <Label for="add-scanner-name">{{ t('capture.add.name') }}</Label>
        <Input id="add-scanner-name" v-model="name" maxlength="80" :placeholder="t('capture.add.namePlaceholder')" />
      </div>

      <div class="rounded-lg border border-dashed border-border-strong p-3">
        <div class="flex items-center justify-between gap-3">
          <p class="text-sm text-muted-foreground">{{ t('capture.add.discoverBody') }}</p>
          <Button type="button" size="sm" variant="outline" class="shrink-0" :loading="searching" @click="search">
            <Radar /> {{ t('capture.add.discover') }}
          </Button>
        </div>
        <div v-if="searching" class="mt-3 flex items-center gap-2 text-sm text-muted-foreground"><Spinner /> {{ t('capture.add.searching') }}</div>
        <ul v-else-if="found.length" class="mt-3 flex flex-col gap-1" data-testid="found-scanners">
          <li v-for="f in found" :key="f.address">
            <button
              type="button"
              class="flex w-full items-center justify-between gap-3 rounded-md px-2 py-1.5 text-left text-sm hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              @click="pick(f)"
            >
              <span class="min-w-0 truncate font-medium">{{ f.name }}</span>
              <span class="shrink-0 truncate font-mono text-xs text-muted-foreground">{{ f.address }}</span>
            </button>
          </li>
        </ul>
        <p v-else-if="searched" class="mt-3 text-sm text-muted-foreground">{{ discoverNote || t('capture.add.nothingFound') }}</p>
      </div>
    </form>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button type="submit" form="add-scanner-form" :loading="saving" :disabled="!normalized">{{ t('capture.add.save') }}</Button>
    </template>
  </Dialog>
</template>
