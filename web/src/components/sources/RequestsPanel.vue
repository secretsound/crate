<script setup lang="ts">
import { Copy, Link2, Trash2 } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import { apiUrl } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { BASE_PATH } from '@/lib/base'
import { notify, notifyError, notifySuccess } from '@/lib/notify'
import { qk, queryClient } from '@/queries'

import SourceAccessFields from '@/components/access/SourceAccessFields.vue'
const { t } = useI18n()
const list = useQuery({ queryKey: qk.fileRequests, queryFn: () => api.sources.requests.list() })

const title = ref('')
const message = ref('')
const password = ref('')
const maxFiles = ref('0')
const maxMb = ref('32')
const expiry = ref('')
const enabled = ref(true)
const busy = ref(false)

async function refresh() {
  await queryClient.invalidateQueries({ queryKey: qk.fileRequests })
  await queryClient.invalidateQueries({ queryKey: qk.sourcesStatus })
}

async function create() {
  busy.value = true
  try {
    await api.sources.requests.create({
      title: title.value.trim(),
      message: message.value.trim(),
      password: password.value || undefined,
      maxFiles: Number(maxFiles.value) || 0,
      maxFileMb: Number(maxMb.value) || 0,
      enabled: enabled.value,
      expiresAt: expiry.value ? new Date(expiry.value).toISOString() : null,
    })
    title.value = ''
    message.value = ''
    password.value = ''
    expiry.value = ''
    notifySuccess(t('sources.saved'))
    await refresh()
  } catch (err) {
    notifyError(t('sources.failed'), err)
  } finally {
    busy.value = false
  }
}

async function toggle(id: string, on: boolean, current: api.FileRequest) {
  try {
    await api.sources.requests.update(id, {
      title: current.title,
      message: current.message,
      maxFiles: current.maxFiles,
      maxFileMb: current.maxFileMb,
      enabled: on,
      expiresAt: current.expiresAt,
      tagIds: current.tagIds,
      folderId: current.folderId,
    })
    await refresh()
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

async function remove(id: string) {
  try {
    await api.sources.requests.remove(id)
    notify(t('sources.deleted'))
    await refresh()
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

function linkUrl(token: string) {
  return `${window.location.origin}${BASE_PATH}/u/${token}`
}

async function copy(url: string) {
  await navigator.clipboard.writeText(url)
  notify(t('sources.copied'))
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <p class="text-sm text-muted-foreground">{{ t('sources.requests.intro') }}</p>

    <form class="rounded-xl border border-border bg-card p-5 shadow-xs" @submit.prevent="create">
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5 sm:col-span-2">
          <Label for="req-title">{{ t('sources.requests.name') }}</Label>
          <Input id="req-title" v-model="title" required maxlength="200" />
        </div>
        <div class="flex flex-col gap-1.5 sm:col-span-2">
          <Label for="req-message">{{ t('sources.requests.message') }}</Label>
          <Textarea id="req-message" v-model="message" rows="2" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="req-pass">{{ t('sources.requests.password') }}</Label>
          <Input id="req-pass" v-model="password" type="password" autocomplete="new-password" />
          <p class="text-xs text-muted-foreground">{{ t('sources.requests.passwordHint') }}</p>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="req-exp">{{ t('sources.requests.expiry') }}</Label>
          <Input id="req-exp" v-model="expiry" type="date" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="req-max">{{ t('sources.requests.maxFiles') }}</Label>
          <Input id="req-max" v-model="maxFiles" inputmode="numeric" />
          <p class="text-xs text-muted-foreground">{{ t('sources.requests.maxFilesHint') }}</p>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="req-mb">{{ t('sources.requests.maxMb') }}</Label>
          <Input id="req-mb" v-model="maxMb" inputmode="numeric" />
        </div>
      </div>
      <div class="mt-4 flex items-center justify-between gap-3">
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="enabled" />
          {{ t('sources.requests.enabled') }}
        </label>
        <Button type="submit" :loading="busy">{{ t('sources.requests.create') }}</Button>
      </div>
    </form>

    <EmptyState
      v-if="list.isSuccess.value && !(list.data.value?.items.length)"
      :icon="Link2"
      :title="t('sources.requests.empty')"
      :description="t('sources.requests.emptyBody')"
      class="rounded-xl border border-dashed border-border-strong"
    />

    <ul v-if="list.data.value?.items.length" class="flex flex-col gap-3">
      <li v-for="req in list.data.value?.items ?? []" :key="req.id" class="rounded-xl border border-border bg-card p-4 shadow-xs">
        <div class="flex flex-wrap items-start gap-4">
          <img :src="apiUrl(`/file-requests/${req.id}/qr`)" width="112" height="112" alt="" class="size-28 rounded-lg border border-border bg-white p-1" />
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2">
              <h3 class="truncate text-sm font-medium">{{ req.title }}</h3>
              <Badge variant="neutral">{{ t('sources.requests.uploads', { count: req.uploadCount }) }}</Badge>
            </div>
            <p v-if="req.message" class="mt-1 text-sm text-muted-foreground">{{ req.message }}</p>
            <p class="mt-2 break-all font-mono text-xs text-muted-foreground">{{ linkUrl(req.token) }}</p>
            <SourceAccessFields kind="request" :id="req.id" />
            <div class="mt-3 flex flex-wrap items-center gap-2">
              <Button variant="outline" size="sm" @click="copy(linkUrl(req.token))"><Copy /> {{ t('sources.scanners.copy') }}</Button>
              <a :href="linkUrl(req.token)" target="_blank" rel="noreferrer" class="inline-flex h-8 items-center rounded-lg border border-border px-3 text-sm hover:bg-hover">
                {{ t('sources.requests.open') }}
              </a>
              <Switch :model-value="req.enabled" :aria-label="t('sources.requests.enabled')" @update:model-value="toggle(req.id, $event, req)" />
              <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="remove(req.id)"><Trash2 /></Button>
            </div>
          </div>
        </div>
      </li>
    </ul>
  </div>
</template>
