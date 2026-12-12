<script setup lang="ts">
import { Mail, RefreshCw, Trash2 } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import type { EmailPreset, EmailWrite, SourceRun } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import { notify, notifyError, notifySuccess } from '@/lib/notify'
import { qk, queryClient } from '@/queries'

import SourceAccessFields from '@/components/access/SourceAccessFields.vue'
const { t } = useI18n()
const presets = useQuery({ queryKey: qk.emailPresets, queryFn: () => api.sources.email.presets() })
const accounts = useQuery({ queryKey: qk.emailAccounts, queryFn: () => api.sources.email.list() })

const preset = ref<EmailPreset | null>(null)
const name = ref('')
const username = ref('')
const password = ref('')
const host = ref('')
const port = ref('993')
const folder = ref('INBOX')
const consume = ref<'attachments' | 'email' | 'both'>('both')
const enabled = ref(true)
const busy = ref(false)

function pick(p: EmailPreset) {
  preset.value = p
  name.value = p.name
  host.value = p.host
  port.value = String(p.port || 993)
}

function reset() {
  preset.value = null
  password.value = ''
  username.value = ''
}

async function create() {
  if (!preset.value) return
  busy.value = true
  try {
    const body: EmailWrite = {
      name: name.value.trim() || preset.value.name,
      enabled: enabled.value,
      host: host.value.trim(),
      port: Number(port.value) || 993,
      security: preset.value.security || 'tls',
      username: username.value.trim(),
      preset: preset.value.id,
      password: password.value,
      rules: [{ name: 'Inbox', folder: folder.value.trim() || 'INBOX', consume: consume.value, enabled: true }],
    }
    await api.sources.email.create(body)
    notifySuccess(t('sources.saved'))
    reset()
    await queryClient.invalidateQueries({ queryKey: qk.emailAccounts })
    await queryClient.invalidateQueries({ queryKey: qk.sourcesStatus })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  } finally {
    busy.value = false
  }
}

async function toggle(id: string, on: boolean, current: EmailWrite) {
  try {
    await api.sources.email.update(id, { ...current, enabled: on })
    await queryClient.invalidateQueries({ queryKey: qk.emailAccounts })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

async function check(id: string) {
  try {
    const run: SourceRun = await api.sources.email.run(id)
    if (run.status === 'error') notifyError(t('sources.failed'), new Error(run.message))
    else notify(t('sources.checked', { imported: run.imported }))
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

async function remove(id: string) {
  try {
    await api.sources.email.remove(id)
    notify(t('sources.deleted'))
    await queryClient.invalidateQueries({ queryKey: qk.emailAccounts })
    await queryClient.invalidateQueries({ queryKey: qk.sourcesStatus })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <p class="text-sm text-muted-foreground">{{ t('sources.email.intro') }}</p>

    <form v-if="preset" class="rounded-xl border border-border bg-card p-5 shadow-xs" @submit.prevent="create">
      <div class="mb-4 flex items-start justify-between gap-3">
        <div>
          <h2 class="text-[15px] font-semibold tracking-tight">{{ preset.name }}</h2>
          <p class="mt-1 text-sm text-muted-foreground">{{ preset.help }}</p>
        </div>
        <Button type="button" variant="subtle" size="sm" @click="reset">{{ t('sources.email.back') }}</Button>
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="mail-name">{{ t('sources.email.name') }}</Label>
          <Input id="mail-name" v-model="name" required maxlength="200" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="mail-user">{{ t('sources.email.username') }}</Label>
          <Input id="mail-user" v-model="username" required autocomplete="off" />
        </div>
        <div class="flex flex-col gap-1.5 sm:col-span-2">
          <Label for="mail-pass">{{ t('sources.email.password') }}</Label>
          <Input id="mail-pass" v-model="password" type="password" required autocomplete="new-password" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="mail-host">{{ t('sources.email.host') }}</Label>
          <Input id="mail-host" v-model="host" required />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="mail-port">{{ t('sources.email.port') }}</Label>
          <Input id="mail-port" v-model="port" inputmode="numeric" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="mail-folder">{{ t('sources.email.folder') }}</Label>
          <Input id="mail-folder" v-model="folder" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="mail-consume">{{ t('sources.email.consume') }}</Label>
          <select id="mail-consume" v-model="consume" class="h-9 rounded-lg border border-input bg-background px-3 text-sm">
            <option value="attachments">{{ t('sources.email.consumeAttachments') }}</option>
            <option value="email">{{ t('sources.email.consumeEmail') }}</option>
            <option value="both">{{ t('sources.email.consumeBoth') }}</option>
          </select>
        </div>
      </div>
      <div class="mt-4 flex items-center justify-between gap-3">
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="enabled" />
          {{ t('sources.email.enabled') }}
        </label>
        <Button type="submit" :loading="busy">{{ t('sources.email.add') }}</Button>
      </div>
    </form>

    <div v-else class="grid grid-cols-2 gap-3 sm:grid-cols-3">
      <button
        v-for="p in presets.data.value?.items ?? []"
        :key="p.id"
        type="button"
        class="rounded-xl border border-border bg-card p-4 text-left shadow-xs transition-colors hover:border-border-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        @click="pick(p)"
      >
        <Mail class="mb-3 size-4 text-primary-text" />
        <div class="text-sm font-medium">{{ p.name }}</div>
        <div class="mt-1 truncate text-xs text-muted-foreground">{{ p.host || t('sources.email.host') }}</div>
      </button>
    </div>

    <EmptyState
      v-if="accounts.isSuccess.value && !(accounts.data.value?.items.length) && !preset"
      :icon="Mail"
      :title="t('sources.email.empty')"
      :description="t('sources.email.emptyBody')"
      class="rounded-xl border border-dashed border-border-strong"
    />

    <ul v-if="accounts.data.value?.items.length" class="overflow-hidden rounded-xl border border-border bg-card">
      <li v-for="a in accounts.data.value?.items ?? []" :key="a.id" class="flex flex-wrap items-center gap-3 border-b border-border px-4 py-3 last:border-0">
        <div class="min-w-0 flex-1">
          <div class="flex items-center gap-2">
            <span class="truncate text-sm font-medium">{{ a.name }}</span>
            <Badge v-if="a.hasPassword" variant="success">{{ a.username }}</Badge>
          </div>
          <p class="truncate text-xs text-muted-foreground">{{ a.host }}:{{ a.port }}</p>
          <SourceAccessFields kind="email" :id="a.id" />
        </div>
        <Switch
          :model-value="a.enabled"
          @update:model-value="toggle(a.id, $event, { name: a.name, enabled: a.enabled, host: a.host, port: a.port, security: a.security, username: a.username, preset: a.preset })"
        />
        <Button variant="outline" size="sm" @click="check(a.id)"><RefreshCw /> {{ t('sources.email.checkNow') }}</Button>
        <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="remove(a.id)"><Trash2 /></Button>
      </li>
    </ul>
  </div>
</template>
