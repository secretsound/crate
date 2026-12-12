<script setup lang="ts">
import { Folder, Plus } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ID } from '@/api'
import EntityPicker from '@/components/common/EntityPicker.vue'
import PickerPopover from '@/components/common/PickerPopover.vue'
import EntityChips from '@/components/documents/EntityChips.vue'
import TagPill from '@/components/documents/TagPill.vue'
import Label from '@/components/ui/Label.vue'
import { useDocumentTypeOptions, useFolderOptions, useTagOptions } from '@/composables/usePickerOptions'
import { useTags } from '@/queries'
import LocationInput from './LocationInput.vue'

export interface Destination {
  folderId: ID | null
  documentTypeId: ID | null
  tagIds: ID[]
  entityIds: ID[]
  location?: string
}

/** Where the documents land: folder, Kind, tags, entities and optionally a physical location. */
const props = defineProps<{ withLocation?: boolean; idPrefix?: string }>()
const model = defineModel<Destination>({ required: true })
const { t } = useI18n()
const folderOptions = useFolderOptions()
const typeOptions = useDocumentTypeOptions()
const tagOptions = useTagOptions()
const tags = useTags()

const prefix = computed(() => props.idPrefix ?? 'dest')
const folderName = computed(() => folderOptions.value.find((o) => o.id === model.value.folderId)?.label)
const kindName = computed(() => typeOptions.value.find((o) => o.id === model.value.documentTypeId)?.label)
const chosenTags = computed(() => (tags.data.value ?? []).filter((x) => model.value.tagIds.includes(x.id)))

function patch(p: Partial<Destination>) {
  model.value = { ...model.value, ...p }
}

const trigger = 'h-9 w-full rounded-lg border border-input bg-background px-3 shadow-xs'
</script>

<template>
  <div class="grid gap-4 sm:grid-cols-2">
    <div class="flex flex-col gap-1.5">
      <Label :for="`${prefix}-folder`">{{ t('terms.folder') }}</Label>
      <PickerPopover
        :model-value="model.folderId"
        :options="folderOptions"
        :label="t('picker.selectFolder')"
        allow-clear
        :clear-label="t('dialogs.noFolder')"
        :trigger-class="trigger"
        @change="patch({ folderId: ($event as string | null) ?? null })"
      >
        <Folder class="size-3.5 shrink-0 text-muted-foreground" />
        <span v-if="folderName" :id="`${prefix}-folder`" class="truncate">{{ folderName }}</span>
        <span v-else :id="`${prefix}-folder`" class="text-subtle-foreground">{{ t('capture.destination.inbox') }}</span>
      </PickerPopover>
    </div>

    <div class="flex flex-col gap-1.5">
      <Label :for="`${prefix}-kind`">{{ t('terms.kind') }}</Label>
      <PickerPopover
        :model-value="model.documentTypeId"
        :options="typeOptions"
        :label="t('picker.selectKind')"
        allow-clear
        :trigger-class="trigger"
        @change="patch({ documentTypeId: ($event as string | null) ?? null })"
      >
        <span v-if="kindName" :id="`${prefix}-kind`" class="truncate">{{ kindName }}</span>
        <span v-else :id="`${prefix}-kind`" class="text-subtle-foreground">{{ t('common.none') }}</span>
      </PickerPopover>
    </div>

    <div class="flex flex-col gap-1.5">
      <Label>{{ t('terms.tags') }}</Label>
      <div class="flex min-h-9 flex-wrap items-center gap-1">
        <TagPill
          v-for="tag in chosenTags"
          :key="tag.id"
          :name="tag.name"
          :color="tag.color"
          removable
          size="md"
          @remove="patch({ tagIds: model.tagIds.filter((id) => id !== tag.id) })"
        />
        <PickerPopover
          :model-value="model.tagIds"
          :options="tagOptions"
          :label="t('picker.selectTags')"
          multiple
          hide-chevron
          trigger-class="w-auto min-h-6 h-6 px-1.5 text-xs text-muted-foreground border border-dashed border-border-strong pointer-coarse:min-h-8"
          @change="patch({ tagIds: ($event as string[]) ?? [] })"
        >
          <Plus class="size-3" /> {{ chosenTags.length ? '' : t('picker.selectTags') }}
        </PickerPopover>
      </div>
    </div>

    <div class="flex flex-col gap-1.5">
      <Label>{{ t('document.entities') }}</Label>
      <div class="flex min-h-9 flex-wrap items-center gap-1">
        <EntityChips :ids="model.entityIds" removable size="md" @remove="patch({ entityIds: model.entityIds.filter((id) => id !== $event) })" />
        <EntityPicker
          :model-value="model.entityIds"
          :label="t('entities.select')"
          no-create
          hide-chevron
          trigger-class="w-auto min-h-6 h-6 px-1.5 text-xs text-muted-foreground border border-dashed border-border-strong pointer-coarse:min-h-8"
          @change="patch({ entityIds: $event })"
        >
          <Plus class="size-3" /> {{ model.entityIds.length ? '' : t('entities.select') }}
        </EntityPicker>
      </div>
    </div>

    <div v-if="withLocation" class="flex flex-col gap-1.5 sm:col-span-2">
      <Label :for="`${prefix}-location`">{{ t('capture.location.label') }}</Label>
      <LocationInput :id="`${prefix}-location`" :model-value="model.location ?? ''" :placeholder="t('capture.location.placeholder')" @update:model-value="patch({ location: $event })" />
      <p class="text-xs text-muted-foreground">{{ t('capture.location.hint') }}</p>
    </div>
  </div>
</template>
