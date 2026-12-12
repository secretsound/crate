<script setup lang="ts">
import { CalendarDays, Copy, ExternalLink, Plus, RefreshCw, Trash2 } from '@lucide/vue'
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { calendarFeeds, type CalendarFeed, type CalendarFilters } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { absoluteUrl, webcalUrl } from '@/lib/feed-url'
import { formatRelative } from '@/lib/format'
import { notifyError, notifySuccess } from '@/lib/notify'
import { queryClient, useDocumentTypes, useEntities, useTags } from '@/queries'
import { sk, useCalendarFeeds } from '@/queries/smart'
import ChipToggleGroup from './ChipToggleGroup.vue'

const { t, locale } = useI18n()
const feeds = useCalendarFeeds()
const kinds = useDocumentTypes()
const entities = useEntities()
const tags = useTags()

const open = ref(false)
const editing = ref<CalendarFeed | null>(null)
const saving = ref(false)
const form = reactive<{ name: string; filters: CalendarFilters }>({ name: '', filters: { entityIds: [], kindIds: [], tagIds: [] } })
/** The one feed whose secret URL is on screen; it is never shown again. */
const reveal = ref<CalendarFeed | null>(null)
const rotating = ref<CalendarFeed | null>(null)
const rotateBusy = ref(false)

const revealUrl = computed(() => (reveal.value?.path ? absoluteUrl(reveal.value.path) : ''))
const revealWebcal = computed(() => (reveal.value?.path ? webcalUrl(reveal.value.path) : ''))

function startCreate() {
  editing.value = null
  form.name = ''
  form.filters = { entityIds: [], kindIds: [], tagIds: [] }
  open.value = true
}

function startEdit(feed: CalendarFeed) {
  editing.value = feed
  form.name = feed.name
  form.filters = { entityIds: [...feed.filters.entityIds], kindIds: [...feed.filters.kindIds], tagIds: [...feed.filters.tagIds] }
  open.value = true
}

async function save() {
  saving.value = true
  try {
    const body = { name: form.name, filters: form.filters }
    if (editing.value) {
      await calendarFeeds.update(editing.value.id, body)
      notifySuccess(t('smart.calendar.saved'))
    } else {
      reveal.value = await calendarFeeds.create(body)
    }
    await queryClient.invalidateQueries({ queryKey: sk.calendarFeeds })
    open.value = false
  } catch (err) {
    notifyError(t('common.save'), err)
  } finally {
    saving.value = false
  }
}

async function rotate() {
  if (!rotating.value) return
  rotateBusy.value = true
  try {
    reveal.value = await calendarFeeds.rotate(rotating.value.id)
    rotating.value = null
    await queryClient.invalidateQueries({ queryKey: sk.calendarFeeds })
  } catch (err) {
    notifyError(t('smart.calendar.rotate'), err)
  } finally {
    rotateBusy.value = false
  }
}

async function remove(feed: CalendarFeed) {
  try {
    await calendarFeeds.remove(feed.id)
    if (reveal.value?.id === feed.id) reveal.value = null
    await queryClient.invalidateQueries({ queryKey: sk.calendarFeeds })
  } catch (err) {
    notifyError(t('common.delete'), err)
  }
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    notifySuccess(t('smart.calendar.copied'))
  } catch (err) {
    notifyError(t('smart.calendar.copyUrl'), err)
  }
}

function filterSummary(feed: CalendarFeed): string {
  const parts: string[] = []
  const names = (ids: string[], list: { id: string; name: string }[] | undefined) =>
    ids.map((id) => list?.find((x) => x.id === id)?.name).filter(Boolean).join(', ')
  if (feed.filters.kindIds.length) parts.push(names(feed.filters.kindIds, kinds.data.value))
  if (feed.filters.entityIds.length) parts.push(names(feed.filters.entityIds, entities.data.value))
  if (feed.filters.tagIds.length) parts.push(names(feed.filters.tagIds, tags.data.value))
  return parts.length ? t('smart.calendar.filterSummary', { parts: parts.join(' · ') }) : t('smart.calendar.noFilters')
}
</script>

<template>
  <section id="calendar" class="mt-10 rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="calendar-heading">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <h2 id="calendar-heading" class="flex items-center gap-2 text-[15px] font-semibold tracking-tight">
          <CalendarDays class="size-4 text-muted-foreground" aria-hidden="true" /> {{ t('smart.calendar.title') }}
        </h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('smart.calendar.subtitle') }}</p>
      </div>
      <Button size="sm" variant="secondary" @click="startCreate"><Plus /> {{ t('smart.calendar.create') }}</Button>
    </div>

    <div v-if="reveal && reveal.token" role="status" class="mt-4 rounded-lg border border-ring/40 bg-primary-soft p-3" data-calendar-reveal>
      <p class="text-sm font-medium">{{ t('smart.calendar.newLinkTitle') }}</p>
      <p class="mt-0.5 text-[13px] text-muted-foreground">{{ t('smart.calendar.newLinkBody') }}</p>
      <div class="mt-2 flex flex-col gap-2">
        <label class="grid gap-1">
          <span class="text-xs text-muted-foreground">{{ t('smart.calendar.url') }}</span>
          <span class="flex items-center gap-2">
            <code class="min-w-0 flex-1 truncate rounded-md bg-background px-2 py-1.5 font-mono text-xs select-all">{{ revealUrl }}</code>
            <Button size="sm" variant="outline" @click="copy(revealUrl)"><Copy /> {{ t('smart.calendar.copyUrl') }}</Button>
          </span>
        </label>
        <label class="grid gap-1">
          <span class="text-xs text-muted-foreground">{{ t('smart.calendar.webcalUrl') }}</span>
          <span class="flex items-center gap-2">
            <code class="min-w-0 flex-1 truncate rounded-md bg-background px-2 py-1.5 font-mono text-xs select-all">{{ revealWebcal }}</code>
            <Button as="a" size="sm" variant="outline" :href="revealWebcal"><ExternalLink /> {{ t('smart.calendar.webcal') }}</Button>
          </span>
        </label>
      </div>
      <div class="mt-2 flex justify-end">
        <Button size="sm" variant="ghost" @click="reveal = null">{{ t('smart.calendar.done') }}</Button>
      </div>
    </div>

    <ul class="mt-4 divide-y divide-border rounded-lg border border-border">
      <template v-if="feeds.isPending.value">
        <li v-for="i in 2" :key="i" class="px-3 py-3"><Skeleton class="h-4 w-48" /></li>
      </template>
      <li v-else-if="!feeds.data.value?.length" class="px-3 py-3 text-sm text-muted-foreground">{{ t('smart.calendar.empty') }}</li>
      <li v-for="feed in feeds.data.value" v-else :key="feed.id" class="flex flex-wrap items-center gap-3 px-3 py-2.5">
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium">
            {{ feed.name }} <span class="font-mono text-xs font-normal text-muted-foreground">{{ t('smart.calendar.linkHint', { prefix: feed.prefix }) }}</span>
          </div>
          <div class="truncate text-xs text-muted-foreground">
            {{ filterSummary(feed) }} ·
            {{ feed.lastUsedAt ? t('smart.calendar.lastUsed', { when: formatRelative(feed.lastUsedAt, locale) }) : t('smart.calendar.neverUsed') }}
          </div>
        </div>
        <div class="flex flex-wrap gap-1.5">
          <Button size="sm" variant="ghost" @click="startEdit(feed)">{{ t('smart.calendar.editFilters') }}</Button>
          <Button size="sm" variant="secondary" @click="rotating = feed"><RefreshCw /> {{ t('smart.calendar.rotate') }}</Button>
          <Button size="sm" variant="destructive-ghost" :aria-label="t('smart.calendar.remove')" @click="remove(feed)"><Trash2 /></Button>
        </div>
      </li>
    </ul>
    <p class="mt-3 text-xs text-muted-foreground">{{ t('smart.calendar.alarms') }} {{ t('smart.calendar.caldav') }}</p>

    <Dialog v-model:open="open" :title="editing ? t('smart.calendar.editFilters') : t('smart.calendar.create')" size="lg">
      <form id="calendar-form" class="flex flex-col gap-4" @submit.prevent="save">
        <label>
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('smart.calendar.name') }}</span>
          <Input v-model="form.name" maxlength="100" :placeholder="t('smart.calendar.namePlaceholder')" />
        </label>
        <p class="-mb-2 text-[13px] font-medium">{{ t('smart.calendar.filters') }}</p>
        <ChipToggleGroup v-model="form.filters.kindIds" :label="t('smart.calendar.kinds')" :options="kinds.data.value ?? []" :empty-label="t('smart.calendar.allKinds')" />
        <ChipToggleGroup v-model="form.filters.entityIds" :label="t('smart.calendar.entities')" :options="entities.data.value ?? []" :empty-label="t('smart.calendar.allEntities')" />
        <ChipToggleGroup v-model="form.filters.tagIds" :label="t('smart.calendar.tags')" :options="tags.data.value ?? []" :empty-label="t('smart.calendar.allTags')" />
      </form>
      <template #footer>
        <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
        <Button type="submit" form="calendar-form" :loading="saving">{{ editing ? t('common.save') : t('smart.calendar.create') }}</Button>
      </template>
    </Dialog>

    <Dialog :open="!!rotating" :title="t('smart.calendar.rotate')" :description="t('smart.calendar.rotateConfirm')" size="sm" @update:open="(v: boolean) => !v && (rotating = null)">
      <template #footer>
        <Button variant="ghost" @click="rotating = null">{{ t('common.cancel') }}</Button>
        <Button variant="destructive" :loading="rotateBusy" @click="rotate">{{ t('smart.calendar.rotate') }}</Button>
      </template>
    </Dialog>
  </section>
</template>
