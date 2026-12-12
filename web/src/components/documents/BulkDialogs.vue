<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Dialog from '@/components/ui/Dialog.vue'
import Button from '@/components/ui/Button.vue'
import ListboxPicker from '@/components/common/ListboxPicker.vue'
import { useBulk } from '@/stores/bulk'
import {
  useCorrespondentOptions,
  useDocumentTypeOptions,
  useFolderOptions,
  useTagOptions,
} from '@/composables/usePickerOptions'
import { addTags, moveDocuments, removeTags, setCorrespondent, setDocumentType } from '@/composables/useDocumentActions'
import { createTaxonomy } from '@/composables/useTaxonomyActions'
import { notify } from '@/lib/notify'

const { t } = useI18n()
const bulk = useBulk()
const folderOptions = useFolderOptions()
const tagOptions = useTagOptions()
const correspondentOptions = useCorrespondentOptions()
const typeOptions = useDocumentTypeOptions()

const open = ref(false)
const value = ref<string | null | string[]>(null)
const busy = ref(false)

watch(
  () => bulk.request,
  (req) => {
    if (!req) return
    value.value = req.kind === 'addTags' || req.kind === 'removeTags' ? [] : null
    open.value = true
  },
)
watch(open, (o) => {
  if (!o) bulk.request = null
})

const kind = computed(() => bulk.request?.kind)
const count = computed(() => bulk.request?.ids.length ?? 0)

const config = computed(() => {
  switch (kind.value) {
    case 'move':
      return { title: t('dialogs.moveTitle'), options: folderOptions.value, multiple: false, clear: t('dialogs.noFolder'), create: false }
    case 'addTags':
      return { title: t('dialogs.tagsTitle'), options: tagOptions.value, multiple: true, create: true }
    case 'removeTags':
      return { title: t('dialogs.removeTagsTitle'), options: tagOptions.value, multiple: true, create: false }
    case 'correspondent':
      return { title: t('dialogs.fromTitle'), options: correspondentOptions.value, multiple: false, clear: t('common.none'), create: true }
    case 'documentType':
      return { title: t('dialogs.kindTitle'), options: typeOptions.value, multiple: false, clear: t('common.none'), create: true }
    default:
      return { title: '', options: [], multiple: false, create: false }
  }
})

async function onCreate(name: string) {
  const k = kind.value
  const taxonomy = k === 'addTags' ? 'tags' : k === 'correspondent' ? 'correspondents' : 'documentTypes'
  const item = await createTaxonomy(taxonomy, name)
  if (!item) return
  notify(t('toasts.created', { name: item.name }))
  if (k === 'addTags') value.value = [...((value.value as string[]) ?? []), item.id]
  else value.value = item.id
}

async function apply() {
  const req = bulk.request
  if (!req) return
  busy.value = true
  try {
    const v = value.value
    switch (req.kind) {
      case 'move':
        await moveDocuments(req.ids, (v as string | null) ?? null)
        break
      case 'addTags':
        if (Array.isArray(v) && v.length) await addTags(req.ids, v)
        notify(t('toasts.tagsAdded'))
        break
      case 'removeTags':
        if (Array.isArray(v) && v.length) await removeTags(req.ids, v)
        notify(t('toasts.tagsRemoved'))
        break
      case 'correspondent':
        await setCorrespondent(req.ids, (v as string | null) ?? null)
        notify(t('toasts.updated'))
        break
      case 'documentType':
        await setDocumentType(req.ids, (v as string | null) ?? null)
        notify(t('toasts.updated'))
        break
    }
    req.onDone?.()
    open.value = false
  } catch {
    // errors are toasted by the action
  } finally {
    busy.value = false
  }
}

function onPick() {
  // single-choice dialogs apply immediately on pick
  if (!config.value.multiple) void apply()
}
</script>

<template>
  <Dialog
    v-model:open="open"
    :title="config.title"
    :description="kind === 'move' ? t('dialogs.moveDescription', { count }, count) : t('dialogs.appliesTo', { count }, count)"
    size="sm"
    body-class="p-0"
  >
    <ListboxPicker
      v-if="open"
      v-model="value"
      :options="config.options"
      :multiple="config.multiple"
      :allow-create="config.create"
      :allow-clear="!!config.clear"
      :clear-label="config.clear"
      max-height="20rem"
      @create="onCreate"
      @pick="onPick"
    />
    <template v-if="config.multiple" #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button :loading="busy" :disabled="!Array.isArray(value) || !value.length" @click="apply">{{ t('dialogs.apply') }}</Button>
    </template>
  </Dialog>
</template>
