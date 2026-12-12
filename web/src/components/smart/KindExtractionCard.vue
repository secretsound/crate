<script setup lang="ts">
import { Plus, Sparkles, Trash2 } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { facts, type ExtractionField } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { notify, notifyError } from '@/lib/notify'
import { queryClient, useDocumentTypes, useFields } from '@/queries'
import { sk, useKindExtraction } from '@/queries/smart'

const MAX_FIELDS = 20
const { t } = useI18n()
const kinds = useDocumentTypes()
const defs = useFields()

const kindId = ref('')
const extraction = useKindExtraction(kindId)
const rows = ref<ExtractionField[]>([])
const prompt = ref('')
const saving = ref(false)

watch(
  () => extraction.data.value,
  (d) => {
    if (!d || d.kindId !== kindId.value) return
    rows.value = d.fields.map((f) => ({ ...f }))
    prompt.value = d.prompt
  },
  { immediate: true },
)
watch(kindId, () => {
  rows.value = []
  prompt.value = ''
})

const fieldOptions = computed(() => defs.data.value ?? [])

function add() {
  if (rows.value.length < MAX_FIELDS) rows.value.push({ key: '', label: '', hint: '' })
}

/** Picking a linked field fills an empty label with the field's name. */
function linked(row: ExtractionField, key: string) {
  row.key = key
  const def = fieldOptions.value.find((f) => f.key === key)
  if (def && !row.label.trim()) row.label = def.name
}

async function save() {
  if (!kindId.value) return
  saving.value = true
  try {
    const saved = await facts.saveExtraction(kindId.value, { fields: rows.value, prompt: prompt.value })
    queryClient.setQueryData(sk.extraction(kindId.value), saved)
    rows.value = saved.fields.map((f) => ({ ...f }))
    prompt.value = saved.prompt
    notify(t('smart.facts.extraction.saved'))
  } catch (err) {
    notifyError(t('smart.facts.extraction.save'), err)
  } finally {
    saving.value = false
  }
}

function clear() {
  rows.value = []
  prompt.value = ''
}
</script>

<template>
  <section class="mx-auto w-full max-w-3xl px-4 pb-10 md:px-8" aria-labelledby="kind-extraction-heading">
    <div class="rounded-xl border border-border bg-card p-5 shadow-xs">
      <h2 id="kind-extraction-heading" class="flex items-center gap-2 text-[15px] font-semibold tracking-tight">
        <Sparkles class="size-4 text-muted-foreground" aria-hidden="true" /> {{ t('smart.facts.extraction.title') }}
      </h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('smart.facts.extraction.subtitle') }}</p>

      <label class="mt-4 block">
        <span class="mb-1.5 block text-[13px] font-medium">{{ t('smart.facts.extraction.pickKind') }}</span>
        <select
          v-model="kindId"
          class="h-9 w-full rounded-lg border border-input bg-background px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20 sm:w-72"
        >
          <option value="">{{ t('smart.facts.extraction.pickPlaceholder') }}</option>
          <option v-for="k in kinds.data.value" :key="k.id" :value="k.id">{{ k.name }}</option>
        </select>
      </label>

      <form v-if="kindId" class="mt-5 flex flex-col gap-4" @submit.prevent="save">
        <fieldset class="min-w-0">
          <legend class="mb-1.5 text-[13px] font-medium">{{ t('smart.facts.extraction.fields') }}</legend>
          <p v-if="!rows.length" class="text-sm text-muted-foreground">{{ t('smart.facts.extraction.none') }}</p>
          <ul class="flex flex-col gap-2">
            <li v-for="(row, i) in rows" :key="i" class="grid gap-2 rounded-lg border border-border p-2.5 sm:grid-cols-[1fr_1fr_auto]">
              <label class="min-w-0">
                <span class="sr-only">{{ t('smart.facts.extraction.label') }}</span>
                <Input v-model="row.label" maxlength="80" :placeholder="t('smart.facts.extraction.labelPlaceholder')" />
              </label>
              <label class="min-w-0">
                <span class="sr-only">{{ t('smart.facts.extraction.field') }}</span>
                <select
                  :value="row.key"
                  class="h-9 w-full rounded-lg border border-input bg-background px-2 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20"
                  @change="linked(row, ($event.target as HTMLSelectElement).value)"
                >
                  <option value="">{{ t('smart.facts.extraction.noField') }}</option>
                  <option v-for="f in fieldOptions" :key="f.id" :value="f.key">{{ f.name }}</option>
                </select>
              </label>
              <Button type="button" variant="destructive-ghost" size="icon" class="sm:row-span-2 sm:col-start-3 sm:row-start-1" :aria-label="t('smart.facts.extraction.remove')" @click="rows.splice(i, 1)">
                <Trash2 />
              </Button>
              <label class="min-w-0 sm:col-span-2">
                <span class="sr-only">{{ t('smart.facts.extraction.hint') }}</span>
                <Input v-model="row.hint" maxlength="300" :placeholder="t('smart.facts.extraction.hintPlaceholder')" />
              </label>
            </li>
          </ul>
          <div class="mt-2 flex items-center gap-3">
            <Button type="button" variant="secondary" size="sm" :disabled="rows.length >= MAX_FIELDS" @click="add"><Plus /> {{ t('smart.facts.extraction.add') }}</Button>
            <span v-if="rows.length >= MAX_FIELDS" class="text-xs text-muted-foreground">{{ t('smart.facts.extraction.limit', { count: MAX_FIELDS }) }}</span>
          </div>
        </fieldset>

        <label class="block">
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('smart.facts.extraction.prompt') }}</span>
          <Textarea v-model="prompt" maxlength="2000" :placeholder="t('smart.facts.extraction.promptPlaceholder')" />
        </label>

        <div class="flex justify-end gap-2">
          <Button type="button" variant="ghost" @click="clear">{{ t('smart.facts.extraction.reset') }}</Button>
          <Button type="submit" :loading="saving">{{ t('smart.facts.extraction.save') }}</Button>
        </div>
      </form>
    </div>
  </section>
</template>
