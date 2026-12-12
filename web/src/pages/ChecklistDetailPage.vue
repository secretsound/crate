<script setup lang="ts">
import { ArrowLeft, FileText, Link2, Paperclip, Plus, Sparkles, Trash2, X } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { checklists, type Checklist, type ChecklistBody, type ChecklistItem, type ChecklistItemBody } from '@/api/smart'
import ChecklistAttachDialog from '@/components/smart/ChecklistAttachDialog.vue'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Progress from '@/components/ui/Progress.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDate } from '@/lib/format'
import { notifyError } from '@/lib/notify'
import { queryClient, useEntities } from '@/queries'
import { sk, useChecklist } from '@/queries/smart'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const id = computed(() => String(route.params.id ?? ''))
const query = useChecklist(id)
const entities = useEntities()
const list = computed(() => query.data.value)
const items = computed(() => list.value?.items ?? [])
const pct = computed(() => (list.value?.progress.total ? list.value.progress.done / list.value.progress.total : 0))
const complete = computed(() => !!list.value?.progress.total && list.value.progress.done === list.value.progress.total)

const busy = ref(false)

/** Runs a change and stores the fresh checklist the server sends back. */
async function mutate(action: () => Promise<Checklist>) {
  busy.value = true
  try {
    queryClient.setQueryData(sk.checklist(id.value), await action())
    await queryClient.invalidateQueries({ queryKey: sk.checklists, exact: true })
  } catch (err) {
    notifyError(t('smart.checklists.saveFailed'), err)
  } finally {
    busy.value = false
  }
}

const patch = (body: ChecklistBody) => mutate(() => checklists.update(id.value, body))
const patchItem = (item: ChecklistItem, body: ChecklistItemBody) => mutate(() => checklists.updateItem(id.value, item.id, body))

const newTitle = ref('')
async function addItem() {
  const title = newTitle.value.trim()
  if (!title) return
  await mutate(() => checklists.addItem(id.value, { title }))
  newTitle.value = ''
}

const attachFor = ref<ChecklistItem | null>(null)
const attachOpen = computed({
  get: () => !!attachFor.value,
  set: (v) => {
    if (!v) attachFor.value = null
  },
})
function attach(doc: { id: string }) {
  const item = attachFor.value
  if (item) void mutate(() => checklists.attach(id.value, item.id, doc.id))
}

const confirmDelete = ref(false)
async function remove() {
  try {
    await checklists.remove(id.value)
    await queryClient.invalidateQueries({ queryKey: sk.checklists })
    confirmDelete.value = false
    await router.replace('/checklists')
  } catch (err) {
    notifyError(t('smart.checklists.deleteFailed'), err)
  }
}

function onToggle(item: ChecklistItem, value: boolean | 'indeterminate') {
  void patchItem(item, { done: value === true })
}

function matchHint(item: ChecklistItem): string {
  const r = item.rule
  return [r.kind && `${t('smart.checklists.rule.kind')}: ${r.kind}`, r.tag && `${t('smart.checklists.rule.tag')}: ${r.tag}`, r.field && `${t('smart.checklists.rule.field')}: ${r.field}`, r.text && `${t('smart.checklists.rule.text')}: ${r.text}`, r.entity && r.entity !== '$assigned' && `${t('smart.checklists.rule.entity')}: ${r.entity}`]
    .filter(Boolean)
    .join(' · ')
}
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8">
    <RouterLink to="/checklists" class="mb-4 inline-flex items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground">
      <ArrowLeft class="size-4" /> {{ t('smart.checklists.title') }}
    </RouterLink>

    <div v-if="query.isPending.value" class="flex flex-col gap-2"><Skeleton class="h-24 rounded-xl" /><Skeleton v-for="i in 4" :key="i" class="h-14 rounded-xl" /></div>
    <EmptyState v-else-if="!list" :title="t('smart.checklists.notFound')" class="rounded-xl border border-dashed border-border-strong" />
    <template v-else>
      <header class="mb-5 rounded-xl border border-border bg-card p-4 shadow-xs">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="min-w-0">
            <h1 class="text-xl font-semibold tracking-tight">{{ list.name }}</h1>
            <p v-if="list.description" class="mt-1 text-sm text-muted-foreground">{{ list.description }}</p>
          </div>
          <Button variant="ghost" size="sm" :aria-label="t('smart.checklists.delete')" @click="confirmDelete = true"><Trash2 /> {{ t('common.delete') }}</Button>
        </div>
        <div class="mt-4 flex items-center gap-3">
          <Progress class="flex-1" :value="pct" :tone="complete ? 'success' : 'primary'" :label="list.name" />
          <span class="text-xs tabular-nums text-muted-foreground">{{ t('smart.checklists.progress', { done: list.progress.done, total: list.progress.total }) }}</span>
        </div>
        <div class="mt-4 grid gap-3 sm:grid-cols-2">
          <label class="flex flex-col gap-1 text-xs font-medium text-muted-foreground">
            {{ t('smart.checklists.entity') }}
            <select
              :value="list.entityId ?? ''"
              class="h-9 rounded-lg border border-input bg-background px-3 text-sm font-normal text-foreground shadow-xs focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20 focus-visible:outline-none"
              @change="patch({ entityId: ($event.target as HTMLSelectElement).value || null })"
            >
              <option value="">{{ t('smart.checklists.noEntity') }}</option>
              <option v-for="e in entities.data.value ?? []" :key="e.id" :value="e.id">{{ e.name }}</option>
            </select>
          </label>
          <label class="flex flex-col gap-1 text-xs font-medium text-muted-foreground">
            {{ t('smart.checklists.due') }}
            <Input type="date" class="font-normal" :model-value="list.dueDate ?? ''" @change="patch({ dueDate: ($event.target as HTMLInputElement).value || null })" />
          </label>
        </div>
      </header>

      <ul class="flex flex-col gap-2" data-checklist-items>
        <li v-for="item in items" :key="item.id" class="rounded-xl border border-border bg-card p-3 shadow-xs" :data-complete="item.complete || undefined">
          <div class="flex items-start gap-3">
            <Checkbox
              class="mt-0.5"
              :model-value="item.complete"
              :disabled="busy || (item.auto && !item.done)"
              :aria-label="item.title"
              @update:model-value="onToggle(item, $event)"
            />
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <h3 class="text-sm font-medium" :class="item.complete && 'text-muted-foreground line-through decoration-border-strong'">{{ item.title }}</h3>
                <span v-if="item.auto && !item.done" class="inline-flex items-center gap-1 rounded-full bg-success-soft px-2 py-0.5 text-[11px] font-medium text-success">
                  <Sparkles class="size-3" /> {{ t('smart.checklists.autoLinked') }}
                </span>
                <span v-if="item.dueDate" class="text-xs text-muted-foreground">{{ t('smart.checklists.dueOn', { date: formatDate(item.dueDate, locale) }) }}</span>
              </div>
              <p v-if="item.description" class="mt-0.5 text-sm text-muted-foreground">{{ item.description }}</p>

              <ul v-if="item.matched.length || item.attached.length" class="mt-2 flex flex-col gap-1">
                <li v-for="d in item.attached" :key="`a-${d.id}`" class="flex items-center gap-1.5 text-xs">
                  <Paperclip class="size-3.5 shrink-0 text-muted-foreground" />
                  <RouterLink :to="`/documents/${d.id}`" class="truncate hover:underline">{{ d.title }}</RouterLink>
                  <button
                    type="button"
                    class="rounded p-0.5 text-muted-foreground hover:bg-hover hover:text-foreground"
                    :aria-label="t('smart.checklists.detach', { title: d.title })"
                    @click="mutate(() => checklists.detach(id, item.id, d.id))"
                  >
                    <X class="size-3" />
                  </button>
                </li>
                <li v-for="d in item.matched" :key="`m-${d.id}`" class="flex items-center gap-1.5 text-xs">
                  <Link2 class="size-3.5 shrink-0 text-muted-foreground" />
                  <RouterLink :to="`/documents/${d.id}`" class="truncate hover:underline">{{ d.title }}</RouterLink>
                </li>
                <li v-if="item.matchedCount > item.matched.length" class="pl-5 text-xs text-muted-foreground">
                  {{ t('smart.checklists.moreMatches', { count: item.matchedCount - item.matched.length }) }}
                </li>
              </ul>
              <p v-else-if="matchHint(item)" class="mt-1.5 text-xs text-subtle-foreground">{{ t('smart.checklists.looksFor', { rule: matchHint(item) }) }}</p>
            </div>
            <div class="flex shrink-0 items-center">
              <Button variant="ghost" size="icon-sm" :aria-label="t('smart.checklists.attach')" @click="attachFor = item"><FileText /></Button>
              <Button variant="ghost" size="icon-sm" :aria-label="t('smart.checklists.removeItem', { title: item.title })" @click="mutate(() => checklists.removeItem(id, item.id))"><Trash2 /></Button>
            </div>
          </div>
        </li>
      </ul>

      <form class="mt-3 flex gap-2" @submit.prevent="addItem">
        <Input v-model="newTitle" :placeholder="t('smart.checklists.addPlaceholder')" :aria-label="t('smart.checklists.addPlaceholder')" maxlength="300" />
        <Button type="submit" variant="outline" :disabled="!newTitle.trim() || busy"><Plus /> {{ t('smart.checklists.add') }}</Button>
      </form>
      <p class="mt-6 text-xs text-muted-foreground">{{ t('smart.checklists.how') }}</p>
    </template>

    <ChecklistAttachDialog v-model:open="attachOpen" @pick="attach" />
    <Dialog v-model:open="confirmDelete" :title="t('smart.checklists.delete')" :description="t('smart.checklists.deleteBody')" size="sm">
      <template #footer>
        <Button variant="ghost" @click="confirmDelete = false">{{ t('common.cancel') }}</Button>
        <Button variant="destructive" @click="remove">{{ t('common.delete') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
