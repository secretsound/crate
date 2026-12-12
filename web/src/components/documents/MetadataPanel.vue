<script setup lang="ts">
import { Download, FileDown, Folder, Plus, Trash2 } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { Document, DocumentPatch, PaperStatus } from '@/api'
import LocationInput from '@/components/capture/LocationInput.vue'
import SuggestionChips from '@/components/ai/SuggestionChips.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Switch from '@/components/ui/Switch.vue'
import Textarea from '@/components/ui/Textarea.vue'
import PickerPopover from '@/components/common/PickerPopover.vue'
import CustomFields from './CustomFields.vue'
import RelationsPanel from './RelationsPanel.vue'
import VersionsPanel from './VersionsPanel.vue'
import TagPill from './TagPill.vue'
import MetaField from './MetaField.vue'
import StatusBadge from './StatusBadge.vue'
import { useDocLookups } from './useDocLookups'
import EntityPicker from '@/components/common/EntityPicker.vue'
import EntityChips from './EntityChips.vue'
import { docEntityIds } from '@/lib/entities'
import {
  useCorrespondentOptions,
  useDocumentTypeOptions,
  useFolderOptions,
  useTagOptions,
} from '@/composables/usePickerOptions'
import { createTaxonomy, type TaxonomyKind } from '@/composables/useTaxonomyActions'
import { updateDocument } from '@/composables/useDocumentActions'
import { useSpaces } from '@/queries/access'
import { guardDownloadClick, withReauth } from '@/lib/reauth'
import { notifyError } from '@/lib/notify'
import { invalidateDocumentData } from '@/queries/cache'
import { queryClient } from '@/queries/client'
import { ck } from '@/queries/capture'
import { spaceLabel } from '@/composables/useActiveSpace'
import { formatBytes, formatDateTime, mimeLabel, toDateInput } from '@/lib/format'

const props = defineProps<{ doc: Document }>()
const emit = defineEmits<{ delete: [] }>()
const { t, locale } = useI18n()
const look = useDocLookups()
const folderOptions = useFolderOptions()
const tagOptions = useTagOptions()
const correspondentOptions = useCorrespondentOptions()
const typeOptions = useDocumentTypeOptions()
const entityIds = computed(() => docEntityIds(props.doc))

const spaces = useSpaces()
const sens = computed(() => props.doc.sensitivity === 'sensitive' || props.doc.sensitivity === 'secret')
const sensitivityOptions = ['normal', 'sensitive', 'secret'] as const

const saving = ref(false)
const showSaved = ref(false)
let savedTimer: ReturnType<typeof setTimeout> | undefined

async function save(patch: DocumentPatch) {
  saving.value = true
  try {
    await withReauth(() => updateDocument(props.doc.id, patch))
    showSaved.value = true
    clearTimeout(savedTimer)
    savedTimer = setTimeout(() => (showSaved.value = false), 2500)
  } catch {
    // toasted + rolled back
  } finally {
    saving.value = false
  }
}

async function classify(action: 'setSensitivity' | 'setSpace', value: string) {
  saving.value = true
  try {
    await withReauth(() =>
      api.documents.bulk(
        action === 'setSensitivity'
          ? { ids: [props.doc.id], action, sensitivity: value as 'normal' | 'sensitive' | 'secret' }
          : { ids: [props.doc.id], action, spaceId: value },
      ),
    )
    await invalidateDocumentData(queryClient)
    showSaved.value = true
    clearTimeout(savedTimer)
    savedTimer = setTimeout(() => (showSaved.value = false), 2500)
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    saving.value = false
  }
}

const tags = computed(() => look.card(props.doc).tags ?? [])

async function createAndAssign(kind: TaxonomyKind, name: string) {
  const item = await createTaxonomy(kind, name)
  if (!item) return
  if (kind === 'tags') void save({ tagIds: [...props.doc.tagIds, item.id] })
  else if (kind === 'correspondents') void save({ correspondentId: item.id })
  else void save({ documentTypeId: item.id })
}

// local editable state for text-ish fields
const date = ref('')
const asn = ref<string | number | null>('')
const notes = ref('')
const location = ref('')
const paperOptions = ['shred_ok', 'keep_original', 'unknown'] as const
watch(
  () => props.doc,
  (d) => {
    date.value = toDateInput(d.documentDate)
    asn.value = d.asn ?? ''
    location.value = d.location ?? ''
    notes.value = d.notes ?? ''
  },
  { immediate: true },
)

function saveDate() {
  const v = date.value || null
  if (v !== (props.doc.documentDate ? toDateInput(props.doc.documentDate) : null)) void save({ documentDate: v })
}

function saveAsn() {
  const raw = String(asn.value ?? '').trim()
  const v = raw === '' ? null : Number.parseInt(raw, 10)
  if (v !== null && (!Number.isFinite(v) || v < 0)) {
    asn.value = props.doc.asn ?? ''
    return
  }
  if (v !== props.doc.asn) void save({ asn: v })
}

function saveLocation(v: string) {
  if (v !== (props.doc.location ?? '')) {
    void save({ location: v }).then(() => queryClient.invalidateQueries({ queryKey: ck.locations }))
  }
}

function saveNotes() {
  if (notes.value !== (props.doc.notes ?? '')) void save({ notes: notes.value })
}

const folderPath = computed(() => look.folder(props.doc))
</script>

<template>
  <div class="flex flex-col gap-6">
    <section class="flex flex-col gap-1">
      <div class="mb-1 flex h-5 items-center justify-between">
        <h2 class="text-xs font-medium text-muted-foreground">{{ t('document.details') }}</h2>
        <span class="text-xs text-subtle-foreground" aria-live="polite">
          <template v-if="saving">{{ t('common.saving') }}</template>
          <template v-else-if="showSaved">{{ t('common.saved') }}</template>
        </span>
      </div>

      <MetaField :label="t('terms.folder')" :hint="t('terms.folderHint')">
        <PickerPopover
          :model-value="doc.folderId"
          :options="folderOptions"
          :label="t('picker.selectFolder')"
          allow-clear
          :clear-label="t('dialogs.noFolder')"
          @change="save({ folderId: ($event as string | null) ?? null })"
        >
          <Folder class="size-3.5 shrink-0 text-muted-foreground" />
          <span v-if="folderPath" class="truncate">{{ folderPath }}</span>
          <span v-else class="text-subtle-foreground">{{ t('browse.unfiled') }}</span>
        </PickerPopover>
      </MetaField>

      <MetaField :label="t('terms.tags')" :hint="t('terms.tagsHint')">
        <div class="flex min-h-8 flex-wrap items-center gap-1 py-1 pl-1 pointer-coarse:min-h-11">
          <TagPill
            v-for="tag in tags"
            :key="tag.id"
            :name="tag.name"
            :color="tag.color"
            removable
            size="md"
            @remove="save({ tagIds: doc.tagIds.filter((id) => id !== tag.id) })"
          />
          <PickerPopover
            :model-value="doc.tagIds"
            :options="tagOptions"
            :label="t('picker.selectTags')"
            multiple
            allow-create
            hide-chevron
            trigger-class="w-auto min-h-6 h-6 px-1.5 text-xs text-muted-foreground border border-dashed border-border-strong pointer-coarse:min-h-8"
            @change="save({ tagIds: ($event as string[]) ?? [] })"
            @create="createAndAssign('tags', $event)"
          >
            <Plus class="size-3" /> {{ tags.length ? '' : t('picker.selectTags') }}
          </PickerPopover>
        </div>
      </MetaField>

      <MetaField :label="t('terms.from')" :hint="t('terms.fromHint')">
        <PickerPopover
          :model-value="doc.correspondentId"
          :options="correspondentOptions"
          :label="t('picker.selectFrom')"
          allow-clear
          allow-create
          @change="save({ correspondentId: ($event as string | null) ?? null })"
          @create="createAndAssign('correspondents', $event)"
        >
          <span v-if="look.correspondent(doc)" class="truncate">{{ look.correspondent(doc) }}</span>
          <span v-else class="text-subtle-foreground">{{ t('common.none') }}</span>
        </PickerPopover>
      </MetaField>

      <MetaField :label="t('terms.kind')" :hint="t('terms.kindHint')">
        <PickerPopover
          :model-value="doc.documentTypeId"
          :options="typeOptions"
          :label="t('picker.selectKind')"
          allow-clear
          allow-create
          @change="save({ documentTypeId: ($event as string | null) ?? null })"
          @create="createAndAssign('documentTypes', $event)"
        >
          <span v-if="look.documentType(doc)" class="truncate">{{ look.documentType(doc) }}</span>
          <span v-else class="text-subtle-foreground">{{ t('common.none') }}</span>
        </PickerPopover>
      </MetaField>

      <MetaField :label="t('terms.to')">
        <PickerPopover
          :model-value="doc.toCorrespondentId ?? null"
          :options="correspondentOptions"
          :label="t('terms.to')"
          allow-clear
          @change="save({ toCorrespondentId: ($event as string | null) ?? null })"
        >
          <span class="truncate">{{ correspondentOptions.find((o) => o.id === doc.toCorrespondentId)?.label ?? t('common.none') }}</span>
        </PickerPopover>
      </MetaField>

      <MetaField :label="t('document.entities')" :hint="t('document.entitiesHint')">
        <div class="flex min-h-8 flex-wrap items-center gap-1 py-1 pl-1 pointer-coarse:min-h-11">
          <EntityChips :ids="entityIds" removable size="md" @remove="save({ entityIds: entityIds.filter((id) => id !== $event) })" />
          <EntityPicker
            :model-value="entityIds"
            :label="t('entities.select')"
            hide-chevron
            trigger-class="w-auto min-h-6 h-6 px-1.5 text-xs text-muted-foreground border border-dashed border-border-strong pointer-coarse:min-h-8"
            @change="save({ entityIds: $event })"
          >
            <Plus class="size-3" /> {{ entityIds.length ? '' : t('entities.select') }}
          </EntityPicker>
        </div>
      </MetaField>

      <MetaField :label="t('terms.date')" :hint="t('terms.dateHint')" for="doc-date">
        <Input
          id="doc-date"
          v-model="date"
          type="date"
          class="h-8 border-transparent bg-transparent px-2 shadow-none hover:bg-hover focus-visible:bg-background pointer-coarse:h-11"
          @change="saveDate"
        />
      </MetaField>

      <MetaField :label="t('terms.asn')" :hint="t('terms.asnHint')" for="doc-asn">
        <Input
          id="doc-asn"
          v-model="asn"
          inputmode="numeric"
          pattern="[0-9]*"
          :placeholder="t('document.asnPlaceholder')"
          class="h-8 border-transparent bg-transparent px-2 font-mono text-[13px] shadow-none hover:bg-hover focus-visible:bg-background pointer-coarse:h-11"
          @blur="saveAsn"
          @keydown.enter="($event.target as HTMLInputElement).blur()"
        />
      </MetaField>

      <MetaField :label="t('capture.location.label')" :hint="t('capture.location.hint')" for="doc-location">
        <LocationInput
          id="doc-location"
          v-model="location"
          :placeholder="t('capture.location.placeholder')"
          class="h-8 border-transparent bg-transparent px-2 text-[13px] shadow-none hover:bg-hover focus-visible:bg-background pointer-coarse:h-11"
          @commit="saveLocation"
        />
      </MetaField>

      <MetaField :label="t('capture.paper.label')" :hint="t('capture.paper.hint')" for="doc-paper">
        <select
          id="doc-paper"
          :value="doc.paperStatus ?? ''"
          class="h-8 w-full rounded-lg border border-transparent bg-transparent px-1.5 text-[13px] hover:bg-hover focus-visible:bg-background pointer-coarse:h-11"
          data-testid="doc-paper"
          @change="save({ paperStatus: ($event.target as HTMLSelectElement).value as PaperStatus | '' })"
        >
          <option value="">{{ t('capture.paper.followKind', { status: t(`capture.paper.${doc.paper ?? 'unknown'}`) }) }}</option>
          <option v-for="p in paperOptions" :key="p" :value="p">{{ t(`capture.paper.${p}`) }}</option>
        </select>
      </MetaField>

      <MetaField v-if="doc.sourceUrl" :label="t('capture.source.label')">
        <a
          :href="doc.sourceUrl"
          target="_blank"
          rel="noopener noreferrer nofollow"
          class="block truncate rounded px-2 py-1.5 text-[13px] text-primary-text hover:underline"
          data-testid="doc-source-url"
        >{{ doc.sourceUrl }}</a>
      </MetaField>
    </section>

    <section class="flex flex-col gap-3" data-testid="access-section">
      <MetaField :label="t('access.sensitivity.label')" :hint="t('access.sensitivity.hint')" for="doc-sensitivity">
        <select
          id="doc-sensitivity"
          :value="doc.sensitivity ?? 'normal'"
          class="h-8 w-full rounded-lg border border-transparent bg-transparent px-1.5 text-[13px] hover:bg-hover focus-visible:bg-background pointer-coarse:h-11"
          data-testid="doc-sensitivity"
          @change="classify('setSensitivity', ($event.target as HTMLSelectElement).value)"
        >
          <option v-for="o in sensitivityOptions" :key="o" :value="o">{{ t(`access.sensitivity.${o}`) }}</option>
        </select>
      </MetaField>
      <MetaField v-if="spaces.data.value?.items?.length" :label="t('access.space')" for="doc-space">
        <select
          id="doc-space"
          :value="doc.spaceId ?? ''"
          class="h-8 w-full rounded-lg border border-transparent bg-transparent px-1.5 text-[13px] hover:bg-hover focus-visible:bg-background pointer-coarse:h-11"
          data-testid="doc-space"
          @change="classify('setSpace', ($event.target as HTMLSelectElement).value)"
        >
          <option v-for="sp in spaces.data.value.items" :key="sp.id" :value="sp.id" :disabled="sp.role === 'viewer'">{{ spaceLabel(sp, t) }}</option>
        </select>
      </MetaField>
    </section>

    <section class="flex flex-col gap-3">
      <div class="flex items-center justify-between gap-3">
        <div>
          <div class="text-xs font-medium text-muted-foreground">{{ t('ai.exclude') }}</div>
          <p class="text-xs text-muted-foreground">{{ t('ai.excludeHint') }}</p>
        </div>
        <Switch :model-value="!!doc.excludeFromAi" @update:model-value="save({ excludeFromAi: $event })" />
      </div>
      <SuggestionChips v-if="!doc.excludeFromAi" :document-id="doc.id" />
    </section>

    <section>
      <label for="doc-notes" class="mb-2 block text-xs font-medium text-muted-foreground">{{ t('terms.notes') }}</label>
      <Textarea id="doc-notes" v-model="notes" rows="3" :placeholder="t('document.notesPlaceholder')" class="resize-y" @blur="saveNotes" />
    </section>

    <section>
      <h2 class="mb-2 text-xs font-medium text-muted-foreground">{{ t('document.fileInfo') }}</h2>
      <dl class="grid grid-cols-[6.5rem_minmax(0,1fr)] gap-x-2 gap-y-1.5 text-[13px]">
        <dt class="text-muted-foreground">{{ t('terms.filename') }}</dt>
        <dd class="truncate" :title="doc.originalFilename">{{ doc.originalFilename }}</dd>
        <dt class="text-muted-foreground">{{ t('terms.type') }}</dt>
        <dd>{{ mimeLabel(doc.mimeType, doc.originalFilename) }}</dd>
        <dt class="text-muted-foreground">{{ t('terms.size') }}</dt>
        <dd class="tabular">{{ formatBytes(doc.size, locale) }}</dd>
        <template v-if="doc.pageCount">
          <dt class="text-muted-foreground">{{ t('terms.pages') }}</dt>
          <dd class="tabular">{{ doc.pageCount }}</dd>
        </template>
        <dt class="text-muted-foreground">{{ t('terms.added') }}</dt>
        <dd class="tabular">{{ formatDateTime(doc.createdAt, locale) }}</dd>
        <dt class="text-muted-foreground">{{ t('terms.status') }}</dt>
        <dd><StatusBadge :status="doc.status" /></dd>
        <dt class="text-muted-foreground">{{ t('terms.checksum') }}</dt>
        <dd class="truncate font-mono text-xs text-muted-foreground" :title="doc.checksum">{{ doc.checksum.slice(0, 16) }}…</dd>
      </dl>
    </section>

    <CustomFields :doc="doc" />
    <RelationsPanel :doc-id="doc.id" />
    <VersionsPanel :doc-id="doc.id" />

    <section class="flex flex-col gap-2">
      <Button variant="outline" as="a" :href="api.documents.downloadUrl(doc.id, true)" download @click="guardDownloadClick($event, sens)">
        <Download /> {{ t('actions.downloadOriginal') }}
      </Button>
      <Button v-if="doc.hasArchive" variant="outline" as="a" :href="api.documents.downloadUrl(doc.id)" download @click="guardDownloadClick($event, sens)">
        <FileDown /> {{ t('actions.downloadArchive') }}
      </Button>
      <Button variant="destructive-ghost" @click="emit('delete')"><Trash2 /> {{ t('actions.delete') }}</Button>
    </section>
  </div>
</template>
