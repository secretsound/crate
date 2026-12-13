<script setup lang="ts">
import { DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { ArrowRight, MoreHorizontal, Pencil, Plus, Search, Trash2, type LucideIcon } from '@lucide/vue'
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import ActionMenuItems from '@/components/ui/ActionMenuItems.vue'
import type { MenuAction } from '@/components/ui/actions'
import PageHeader from './PageHeader.vue'
import ColorPicker from './ColorPicker.vue'
import { createTaxonomy, deleteTaxonomy, updateTaxonomy, type TaxonomyKind } from '@/composables/useTaxonomyActions'
import { DEFAULT_TAG_COLOR, safeColor, TAG_COLORS } from '@/lib/palette'
import { notify } from '@/lib/notify'

interface Item {
  id: string
  name: string
  documentCount: number
  color?: string
}

const props = defineProps<{
  kind: TaxonomyKind
  items: Item[] | undefined
  loading: boolean
  title: string
  subtitle: string
  newLabel: string
  emptyTitle: string
  emptyBody: string
  emptyIcon: LucideIcon
  /** query param used on /documents to filter by this item */
  filterParam: 'tag' | 'from' | 'kind'
}>()

const { t } = useI18n()
const router = useRouter()
const filter = ref('')
const isTags = computed(() => props.kind === 'tags')

const filtered = computed(() => {
  const q = filter.value.trim().toLowerCase()
  const list = props.items ?? []
  return q ? list.filter((i) => i.name.toLowerCase().includes(q)) : list
})

// create / edit dialog
const dialogOpen = ref(false)
const editing = ref<Item | null>(null)
const name = ref('')
const color = ref<string>(DEFAULT_TAG_COLOR)
const busy = ref(false)
const nameInput = ref<InstanceType<typeof Input>>()

async function openCreate() {
  editing.value = null
  name.value = filter.value.trim()
  color.value = TAG_COLORS[Math.floor(Math.random() * TAG_COLORS.length)]!.hex
  dialogOpen.value = true
  await nextTick()
  nameInput.value?.focus()
}

async function openEdit(item: Item) {
  editing.value = item
  name.value = item.name
  color.value = safeColor(item.color)
  dialogOpen.value = true
}

async function submit() {
  const n = name.value.trim()
  if (!n) return
  busy.value = true
  if (editing.value) {
    await updateTaxonomy(props.kind, editing.value.id, isTags.value ? { name: n, color: color.value } : { name: n })
    dialogOpen.value = false
  } else {
    const created = await createTaxonomy(props.kind, n, isTags.value ? color.value : undefined)
    if (created) {
      notify(t('toasts.created', { name: created.name }))
      dialogOpen.value = false
    }
  }
  busy.value = false
}

function actions(item: Item): MenuAction[] {
  return [
    { id: 'show', label: t('tags.showDocuments'), icon: ArrowRight, onSelect: () => showDocs(item) },
    { id: 'edit', label: t('common.edit'), icon: Pencil, onSelect: () => openEdit(item) },
    { id: 'delete', label: t('common.delete'), icon: Trash2, destructive: true, separatorBefore: true, onSelect: () => deleteTaxonomy(props.kind, item) },
  ]
}

function showDocs(item: Item) {
  void router.push({ path: '/documents', query: { [props.filterParam]: item.id } })
}
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="title" :subtitle="subtitle">
      <slot name="actions" />
      <Button @click="openCreate"><Plus /> {{ newLabel }}</Button>
    </PageHeader>

    <div v-if="(items?.length ?? 0) > 8" class="relative mb-4">
      <Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
      <Input v-model="filter" type="search" :placeholder="t('taxonomy.filter')" :aria-label="t('taxonomy.filter')" class="pl-9" />
    </div>

    <div v-if="loading" class="overflow-hidden rounded-xl border border-border">
      <div v-for="i in 6" :key="i" class="flex h-12 items-center gap-3 border-b border-border px-4 last:border-0">
        <Skeleton class="size-3 rounded-full" /><Skeleton class="h-4 w-40" /><Skeleton class="ml-auto h-3 w-16" />
      </div>
    </div>

    <EmptyState
      v-else-if="!items?.length"
      :icon="emptyIcon"
      :title="emptyTitle"
      :description="emptyBody"
      class="rounded-xl border border-dashed border-border-strong"
    >
      <Button @click="openCreate"><Plus /> {{ newLabel }}</Button>
    </EmptyState>

    <ul v-else class="overflow-hidden rounded-xl border border-border bg-card">
      <li
        v-for="item in filtered"
        :key="item.id"
        class="group flex h-12 items-center gap-3 border-b border-border px-4 last:border-0 hover:bg-hover/50 pointer-coarse:h-14"
      >
        <span v-if="isTags" class="size-3 shrink-0 rounded-full" :style="{ background: safeColor(item.color) }" aria-hidden="true" />
        <button
          type="button"
          class="min-w-0 flex-1 truncate text-left text-sm font-medium outline-none hover:underline focus-visible:underline"
          @click="showDocs(item)"
        >
          {{ item.name }}
        </button>
        <span class="text-xs text-muted-foreground tabular">{{ t('common.documentsCount', { count: item.documentCount }, item.documentCount) }}</span>
        <DropdownMenuRoot>
          <DropdownMenuTrigger as-child>
            <Button variant="subtle" size="icon-sm" :aria-label="`${t('common.moreActions')}: ${item.name}`"><MoreHorizontal /></Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <ActionMenuItems :items="actions(item)" kind="dropdown" />
          </DropdownMenuContent>
        </DropdownMenuRoot>
      </li>
      <li v-if="!filtered.length" class="px-4 py-8 text-center text-sm text-muted-foreground">{{ t('picker.noResults') }}</li>
    </ul>

    <Dialog v-model:open="dialogOpen" :title="editing ? (isTags ? t('tags.edit') : t('common.edit')) : newLabel" size="sm">
      <form id="taxonomy-form" class="flex flex-col gap-4 pb-1" @submit.prevent="submit">
        <div class="flex flex-col gap-2">
          <Label for="taxonomy-name">{{ t('tags.name') }}</Label>
          <Input id="taxonomy-name" ref="nameInput" v-model="name" :placeholder="isTags ? t('tags.namePlaceholder') : t('taxonomy.namePlaceholder')" maxlength="120" autocomplete="off" />
        </div>
        <div v-if="isTags" class="flex flex-col gap-2">
          <Label>{{ t('tags.color') }}</Label>
          <ColorPicker v-model="color" />
        </div>
      </form>
      <template #footer>
        <Button variant="ghost" @click="dialogOpen = false">{{ t('common.cancel') }}</Button>
        <Button type="submit" form="taxonomy-form" :loading="busy" :disabled="!name.trim()">
          {{ editing ? t('common.save') : t('common.create') }}
        </Button>
      </template>
    </Dialog>
  </div>
</template>
