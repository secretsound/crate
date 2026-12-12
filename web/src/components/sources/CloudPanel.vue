<script setup lang="ts">
import { Cloud, RefreshCw, Trash2 } from '@lucide/vue'
import { computed, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import type { CloudProvider } from '@/api'
import { BASE_PATH } from '@/lib/base'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { notify, notifyError, notifySuccess } from '@/lib/notify'
import { qk, queryClient } from '@/queries'

const selectClass =
  'h-9 w-full min-w-0 rounded-lg border border-input bg-background px-2.5 text-sm text-foreground shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20'

import SourceAccessFields from '@/components/access/SourceAccessFields.vue'
const { t } = useI18n()
const providers = useQuery({ queryKey: qk.cloudProviders, queryFn: () => api.sources.cloud.providers() })
const list = useQuery({ queryKey: qk.cloudSources, queryFn: () => api.sources.cloud.list() })
const status = useQuery({ queryKey: qk.sourcesStatus, queryFn: () => api.sources.status() })

const provider = ref<CloudProvider | null>(null)
const name = ref('')
const remotePath = ref('')
const clientId = ref('')
const clientSecret = ref('')
const mode = ref<'watch' | 'once'>('watch')
const postAction = ref<'keep' | 'move' | 'delete'>('keep')
const fieldValues = ref<Record<string, string>>({})
const paste = ref<Record<string, string>>({})
const mapFolders = ref(true)
const takeoutBusy = ref(false)
const takeoutInput = ref<HTMLInputElement>()
const busy = ref(false)
const connecting = ref<string | null>(null)

function providerMeta(id: string) {
  return providers.data.value?.items.find((item) => item.id === id)
}

function oauthProvider(id: string) {
  return !!providerMeta(id)?.oauth
}

function pasteProvider(id: string) {
  const meta = providerMeta(id)
  return !!meta?.oauth && (meta.builtinClient || id !== 'drive')
}

const redirectUri = computed(() => {
  const path = status.data.value?.oauthCallbackPath || `${BASE_PATH}/api/v1/sources/oauth/callback`
  return `${window.location.origin}${path.startsWith('/') ? path : `/${path}`}`
})

function pick(p: CloudProvider) {
  provider.value = p
  name.value = p.name
  remotePath.value = ''
  clientId.value = ''
  clientSecret.value = ''
  mode.value = 'watch'
  postAction.value = 'keep'
  const next: Record<string, string> = {}
  for (const field of p.fields ?? []) next[field.key] = field.default ?? ''
  fieldValues.value = next
}

function onOAuthMessage(ev: MessageEvent) {
  if (ev.data?.type === 'crate-oauth') {
    void queryClient.invalidateQueries({ queryKey: qk.cloudSources })
  }
}
window.addEventListener('message', onOAuthMessage)
onBeforeUnmount(() => window.removeEventListener('message', onOAuthMessage))

async function create() {
  if (!provider.value) return
  busy.value = true
  try {
    const options: Record<string, string> = {}
    const secrets: Record<string, string> = {}
    if (clientId.value.trim()) options.client_id = clientId.value.trim()
    if (clientSecret.value) secrets.client_secret = clientSecret.value
    for (const field of provider.value.fields ?? []) {
      const value = (fieldValues.value[field.key] ?? '').trim()
      if (!value) continue
      if (field.secret) secrets[field.key] = value
      else options[field.key] = value
    }
    const src = await api.sources.cloud.create({
      name: name.value.trim() || provider.value.name,
      provider: provider.value.id,
      enabled: true,
      remotePath: remotePath.value.trim(),
      mode: mode.value,
      postAction: postAction.value,
      options: Object.keys(options).length ? options : undefined,
      secrets: Object.keys(secrets).length ? secrets : undefined,
    })
    notifySuccess(t('sources.saved'))
    provider.value = null
    await queryClient.invalidateQueries({ queryKey: qk.cloudSources })
    await queryClient.invalidateQueries({ queryKey: qk.sourcesStatus })
    if (src && providers.data.value?.items.find((p) => p.id === src.provider)?.oauth) {
      await connect(src.id, clientId.value, clientSecret.value)
    }
  } catch (err) {
    notifyError(t('sources.failed'), err)
  } finally {
    busy.value = false
  }
}

async function connect(id: string, idValue = '', secret = '') {
  connecting.value = id
  try {
    const started = await api.sources.cloud.startOAuth(id, {
      redirectUrl: redirectUri.value,
      clientId: idValue || undefined,
      clientSecret: secret || undefined,
    })
    window.open(started.authUrl, 'crate-oauth', 'width=520,height=720')
  } catch (err) {
    notifyError(t('sources.failed'), err)
  } finally {
    connecting.value = null
  }
}

async function finishPaste(id: string) {
  try {
    await api.sources.cloud.completeOAuth(id, (paste.value[id] ?? '').trim())
    paste.value = { ...paste.value, [id]: '' }
    notifySuccess(t('sources.saved'))
    await queryClient.invalidateQueries({ queryKey: qk.cloudSources })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

async function run(id: string) {
  try {
    const result = await api.sources.cloud.run(id)
    if (result.status === 'error') notifyError(t('sources.failed'), new Error(result.message))
    else notify(t('sources.synced', { imported: result.imported }))
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

async function uploadTakeout(list: FileList | null) {
  const file = list?.[0]
  if (!file || takeoutBusy.value) return
  takeoutBusy.value = true
  try {
    const body = new FormData()
    body.append('file', file)
    if (mapFolders.value) body.append('mapFolders', 'true')
    const run = await api.sources.cloud.takeout(body)
    if (run.status === 'error') notifyError(t('sources.failed'), new Error(run.message))
    else notify(t('sources.cloud.takeoutStarted'))
  } catch (err) {
    notifyError(t('sources.failed'), err)
  } finally {
    takeoutBusy.value = false
    if (takeoutInput.value) takeoutInput.value.value = ''
  }
}

async function remove(id: string) {
  try {
    await api.sources.cloud.remove(id)
    notify(t('sources.deleted'))
    await queryClient.invalidateQueries({ queryKey: qk.cloudSources })
    await queryClient.invalidateQueries({ queryKey: qk.sourcesStatus })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <p class="text-sm text-muted-foreground">{{ t('sources.cloud.intro') }}</p>

    <form v-if="provider" class="rounded-xl border border-border bg-card p-5 shadow-xs" @submit.prevent="create">
      <div class="mb-4 flex items-start justify-between gap-3">
        <h2 class="text-[15px] font-semibold tracking-tight">{{ provider.name }}</h2>
        <Button type="button" variant="subtle" size="sm" @click="provider = null">{{ t('sources.cloud.back') }}</Button>
      </div>
      <h3 v-if="provider.id === 'drive'" class="mb-2 text-sm font-medium">{{ t('sources.cloud.guideTitle') }}</h3>
      <ol v-if="provider.id === 'drive'" class="mb-4 list-decimal space-y-1.5 pl-5 text-sm text-muted-foreground">
        <li>{{ t('sources.cloud.guide1') }}</li>
        <li>{{ t('sources.cloud.guide2') }}</li>
        <li>{{ t('sources.cloud.guide3') }}</li>
        <li>
          {{ t('sources.cloud.guide4') }}
          <code class="mt-1 block break-all rounded-md bg-muted px-2 py-1 text-xs text-foreground">{{ redirectUri }}</code>
        </li>
        <li>{{ t('sources.cloud.guide5') }}</li>
      </ol>
      <p v-else-if="provider.builtinClient" class="mb-4 text-sm text-muted-foreground">{{ t('sources.cloud.builtinHint') }}</p>
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="cloud-name">{{ t('sources.cloud.name') }}</Label>
          <Input id="cloud-name" v-model="name" required />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="cloud-path">{{ provider.id === 'local' ? t('sources.cloud.localPath') : provider.oauth ? t('sources.cloud.path') : t('sources.cloud.remoteFolder') }}</Label>
          <Input id="cloud-path" v-model="remotePath" :required="provider.id === 'local'" :placeholder="provider.id === 'local' ? t('sources.cloud.localPlaceholder') : ''" />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="cloud-mode">{{ t('sources.cloud.mode') }}</Label>
          <select id="cloud-mode" v-model="mode" :class="selectClass">
            <option value="watch">{{ t('sources.cloud.modeWatch') }}</option>
            <option value="once">{{ t('sources.cloud.modeOnce') }}</option>
          </select>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="cloud-after">{{ t('sources.cloud.postAction') }}</Label>
          <select id="cloud-after" v-model="postAction" :class="selectClass">
            <option value="keep">{{ t('sources.cloud.postKeep') }}</option>
            <option value="move">{{ t('sources.cloud.postMove') }}</option>
            <option value="delete">{{ t('sources.cloud.postDelete') }}</option>
          </select>
        </div>
        <div v-for="field in provider.fields ?? []" :key="field.key" class="flex flex-col gap-1.5" :class="field.type === 'textarea' && 'sm:col-span-2'">
          <Label :for="`cloud-field-${field.key}`">{{ field.label }}</Label>
          <Textarea v-if="field.type === 'textarea'" :id="`cloud-field-${field.key}`" v-model="fieldValues[field.key]" :required="field.required" rows="4" class="font-mono text-xs" />
          <select v-else-if="field.type === 'select'" :id="`cloud-field-${field.key}`" v-model="fieldValues[field.key]" :required="field.required" :class="selectClass">
            <option v-for="opt in field.options ?? []" :key="opt" :value="opt">{{ opt }}</option>
          </select>
          <Input
            v-else
            :id="`cloud-field-${field.key}`"
            v-model="fieldValues[field.key]"
            :type="field.type === 'password' ? 'password' : field.type === 'number' ? 'text' : 'text'"
            :inputmode="field.type === 'number' ? 'numeric' : undefined"
            :required="field.required"
            autocomplete="off"
          />
          <p v-if="field.help" class="text-xs text-muted-foreground">{{ field.help }}</p>
        </div>
        <template v-if="provider.oauth && !provider.builtinClient">
          <div class="flex flex-col gap-1.5">
            <Label for="cloud-id">{{ t('sources.cloud.clientId') }}</Label>
            <Input id="cloud-id" v-model="clientId" required />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="cloud-secret">{{ t('sources.cloud.clientSecret') }}</Label>
            <Input id="cloud-secret" v-model="clientSecret" type="password" required />
          </div>
        </template>
      </div>
      <p v-if="provider.oauth" class="mt-2 text-xs text-muted-foreground">{{ t('sources.cloud.pathHint') }}</p>
      <div class="mt-4 flex justify-end">
        <Button type="submit" :loading="busy">{{ t('sources.cloud.add') }}</Button>
      </div>
    </form>

    <div v-else class="grid grid-cols-2 gap-3 sm:grid-cols-3">
      <button
        v-for="p in providers.data.value?.items ?? []"
        :key="p.id"
        type="button"
        class="rounded-xl border border-border bg-card p-4 text-left shadow-xs transition-colors hover:border-border-strong focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        @click="pick(p)"
      >
        <Cloud class="mb-3 size-4 text-primary-text" />
        <div class="text-sm font-medium">{{ p.name }}</div>
      </button>
    </div>

    <EmptyState
      v-if="list.isSuccess.value && !(list.data.value?.items.length) && !provider"
      :icon="Cloud"
      :title="t('sources.cloud.empty')"
      :description="t('sources.cloud.emptyBody')"
      class="rounded-xl border border-dashed border-border-strong"
    />

    <ul v-if="list.data.value?.items.length" class="overflow-hidden rounded-xl border border-border bg-card">
      <li v-for="src in list.data.value?.items ?? []" :key="src.id" class="border-b border-border px-4 py-3 last:border-0">
        <div class="flex flex-wrap items-center gap-3">
          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-2">
              <span class="truncate text-sm font-medium">{{ src.name }}</span>
              <Badge :variant="src.connected ? 'success' : 'outline'">
                {{ src.connected ? t('sources.cloud.connected') : t('sources.cloud.notConnected') }}
              </Badge>
            </div>
            <p class="truncate text-xs text-muted-foreground">{{ src.provider }}<template v-if="src.remotePath"> · {{ src.remotePath }}</template></p>
            <SourceAccessFields kind="cloud" :id="src.id" />
          </div>
          <Button v-if="!src.connected && oauthProvider(src.provider)" variant="outline" size="sm" :loading="connecting === src.id" @click="connect(src.id)">
            {{ t('sources.cloud.connect') }}
          </Button>
          <Button variant="outline" size="sm" :disabled="!src.connected" @click="run(src.id)"><RefreshCw /> {{ t('sources.cloud.run') }}</Button>
          <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="remove(src.id)"><Trash2 /></Button>
        </div>
        <form v-if="!src.connected && pasteProvider(src.provider)" class="mt-3 flex gap-2" @submit.prevent="finishPaste(src.id)">
          <Input v-model="paste[src.id]" :placeholder="t('sources.cloud.pasteHint')" class="flex-1" />
          <Button type="submit" variant="secondary" size="sm" :disabled="!(paste[src.id] ?? '').trim()">{{ t('sources.cloud.paste') }}</Button>
        </form>
      </li>
    </ul>

    <section v-if="!provider" class="rounded-xl border border-border bg-card p-5 shadow-xs">
      <h2 class="text-[15px] font-semibold tracking-tight">{{ t('sources.cloud.takeoutTitle') }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('sources.cloud.takeoutBody') }}</p>
      <div class="mt-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <label class="flex items-center gap-2 text-sm">
          <Switch v-model="mapFolders" />
          {{ t('sources.cloud.takeoutMap') }}
        </label>
        <Button type="button" variant="outline" :loading="takeoutBusy" @click="takeoutInput?.click()">{{ t('sources.cloud.takeout') }}</Button>
        <input ref="takeoutInput" type="file" accept=".zip,application/zip" class="sr-only" @change="uploadTakeout(($event.target as HTMLInputElement).files)" />
      </div>
    </section>
  </div>
</template>
