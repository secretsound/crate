<script setup lang="ts">
import { BellRing, Plus, Send } from '@lucide/vue'
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { destinations, notifications, type Destination, type DestinationInput, type NotificationPreferences } from '@/api/automations'
import PageHeader from '@/components/common/PageHeader.vue'
import CalendarFeedCard from '@/components/smart/CalendarFeedCard.vue'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Input from '@/components/ui/Input.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { queryClient } from '@/queries'
import { useDestinationProviders, useDestinations, useNotificationPreferences } from '@/queries/automations'
import { qk } from '@/queries/keys'

const { t, te } = useI18n()
const list = useDestinations()
const providers = useDestinationProviders()
const prefsQuery = useNotificationPreferences()

const open = ref(false)
const editing = ref<Destination | null>(null)
const saving = ref(false)
const testingId = ref('')
const form = reactive({
  name: '',
  provider: 'ntfy',
  config: {} as Record<string, string>,
  secrets: {} as Record<string, string>,
  enabled: true,
})

const spec = computed(() => providers.data.value?.find((p) => p.id === form.provider))
const configKeys = computed(() => {
  const keys = new Set([...(spec.value?.requiredConfig ?? [])])
  if (form.provider === 'webhook') ['method', 'bodyTemplate'].forEach((k) => keys.add(k))
  if (form.provider === 'smtp') ['port', 'username', 'security'].forEach((k) => keys.add(k))
  if (form.provider === 'ntfy') keys.add('server')
  return [...keys]
})
const secretKeys = computed(() => spec.value?.secrets ?? [])

function dyn(key: string, fallback: string) {
  const has = te as unknown as (k: string) => boolean
  const tr = t as unknown as (k: string) => string
  return has(key) ? tr(key) : fallback
}
function labelFor(key: string) {
  return dyn(`automations.config.${key}`, key)
}
function providerLabel(id: string) {
  return dyn(`automations.provider.${id}`, id)
}

function resetForm(dest?: Destination) {
  editing.value = dest ?? null
  form.name = dest?.name ?? ''
  form.provider = dest?.provider ?? 'ntfy'
  form.enabled = dest?.enabled ?? true
  form.config = {}
  form.secrets = {}
  if (dest) {
    for (const [k, v] of Object.entries(dest.config ?? {})) form.config[k] = v == null ? '' : String(v)
  }
}

function startCreate() {
  resetForm()
  open.value = true
}
function startEdit(dest: Destination) {
  resetForm(dest)
  open.value = true
}

async function save() {
  saving.value = true
  const config: Record<string, unknown> = {}
  for (const key of configKeys.value) {
    if (form.config[key]) config[key] = form.config[key]
  }
  const secrets: Record<string, string | null> = {}
  for (const key of secretKeys.value) {
    if (form.secrets[key]) secrets[key] = form.secrets[key]
  }
  const body: DestinationInput = { name: form.name, provider: form.provider, config, enabled: form.enabled }
  if (Object.keys(secrets).length) body.secrets = secrets
  try {
    if (editing.value) await destinations.update(editing.value.id, body)
    else await destinations.create(body)
    await queryClient.invalidateQueries({ queryKey: qk.destinations })
    open.value = false
    notifySuccess(t('common.saved'))
  } catch (err) {
    notifyError(t('common.save'), err)
  } finally {
    saving.value = false
  }
}

async function remove(dest: Destination) {
  try {
    await destinations.remove(dest.id)
    await queryClient.invalidateQueries({ queryKey: qk.destinations })
    notifySuccess(t('common.delete'))
  } catch (err) {
    notifyError(t('common.delete'), err)
  }
}

async function test(dest: Destination) {
  testingId.value = dest.id
  try {
    const res = await destinations.test(dest.id)
    if (res.ok) notifySuccess(t('automations.testSent'))
    else notifyError(t('automations.testFailed'), new Error(res.error || t('automations.testFailed')))
  } catch (err) {
    notifyError(t('automations.testFailed'), err)
  } finally {
    testingId.value = ''
  }
}

const prefs = ref<NotificationPreferences>({
  push: true,
  email: false,
  quietHours: { enabled: false, start: '22:00', end: '07:00', timezone: '' },
  pushDevices: 0,
})
watch(
  prefsQuery.data,
  (value) => {
    if (value) prefs.value = JSON.parse(JSON.stringify(value)) as NotificationPreferences
  },
  { immediate: true },
)

const savingPrefs = ref(false)
async function savePrefs() {
  savingPrefs.value = true
  try {
    const saved = await notifications.savePreferences({
      push: prefs.value.push,
      email: prefs.value.email,
      quietHours: prefs.value.quietHours,
    })
    prefs.value = saved
    await queryClient.invalidateQueries({ queryKey: qk.notificationPrefs })
    notifySuccess(t('automations.preferencesSaved'))
  } catch (err) {
    notifyError(t('automations.savePreferences'), err)
  } finally {
    savingPrefs.value = false
  }
}

const pushState = ref('')
function urlBase64ToUint8Array(base64: string) {
  const padding = '='.repeat((4 - (base64.length % 4)) % 4)
  const raw = atob((base64 + padding).replace(/-/g, '+').replace(/_/g, '/'))
  return Uint8Array.from(raw, (c) => c.charCodeAt(0))
}

async function enablePush() {
  pushState.value = ''
  if (!('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
    pushState.value = t('automations.pushUnsupported')
    return
  }
  const reg = await navigator.serviceWorker.getRegistration()
  if (!reg) {
    pushState.value = t('automations.pushNeedsInstall')
    return
  }
  const perm = await Notification.requestPermission()
  if (perm !== 'granted') {
    pushState.value = t('automations.pushDenied')
    return
  }
  try {
    const { publicKey } = await notifications.vapidKey()
    const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: urlBase64ToUint8Array(publicKey) })
    const json = sub.toJSON()
    await notifications.subscribe({
      endpoint: sub.endpoint,
      keys: { p256dh: json.keys?.p256dh ?? '', auth: json.keys?.auth ?? '' },
    })
    await queryClient.invalidateQueries({ queryKey: qk.notificationPrefs })
    notifySuccess(t('automations.pushEnabled'))
  } catch (err) {
    notifyError(t('automations.enablePush'), err)
  }
}

async function testMe() {
  try {
    const res = await notifications.test()
    if (!res.ok) throw new Error(res.error || t('automations.testFailed'))
    await queryClient.invalidateQueries({ queryKey: qk.notifications })
    notifySuccess(t('automations.testSent'))
  } catch (err) {
    notifyError(t('automations.sendTestToMe'), err)
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('automations.destinationsTitle')" :subtitle="t('automations.destinationsSubtitle')">
      <Button @click="startCreate"><Plus /> {{ t('automations.addDestination') }}</Button>
    </PageHeader>

    <div v-if="list.isPending.value" class="space-y-3">
      <Skeleton v-for="i in 2" :key="i" class="h-20 rounded-xl" />
    </div>
    <EmptyState
      v-else-if="!list.data.value?.length"
      :icon="Send"
      :title="t('automations.noDestinations')"
      :description="t('automations.noDestinationsBody')"
    >
      <Button @click="startCreate"><Plus /> {{ t('automations.addDestination') }}</Button>
    </EmptyState>
    <ul v-else class="flex flex-col gap-3">
      <li v-for="dest in list.data.value" :key="dest.id" class="rounded-xl border border-border bg-card p-4 shadow-xs">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="text-sm font-semibold">{{ dest.name }}</h2>
            <p class="mt-0.5 text-sm text-muted-foreground">{{ providerLabel(dest.provider) }}</p>
            <p v-if="dest.lastError" class="mt-1 text-xs text-destructive">{{ dest.lastError }}</p>
          </div>
          <div class="flex flex-wrap gap-2">
            <Button size="sm" variant="secondary" :loading="testingId === dest.id" @click="test(dest)">{{ t('automations.testSend') }}</Button>
            <Button size="sm" variant="ghost" @click="startEdit(dest)">{{ t('common.edit') }}</Button>
            <Button size="sm" variant="destructive-ghost" @click="remove(dest)">{{ t('common.delete') }}</Button>
          </div>
        </div>
      </li>
    </ul>

    <section id="preferences" class="mt-10 rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="prefs-heading">
      <h2 id="prefs-heading" class="text-[15px] font-semibold tracking-tight">{{ t('automations.yourNotifications') }}</h2>
      <p class="mt-1 text-sm text-muted-foreground">{{ t('automations.yourNotificationsBody') }}</p>

      <div class="mt-5 flex flex-col gap-4">
        <label class="flex items-start justify-between gap-4">
          <span>
            <span class="block text-sm font-medium">{{ t('automations.push') }}</span>
            <span class="mt-0.5 block text-sm text-muted-foreground">{{ t('automations.pushBody') }}</span>
          </span>
          <Switch v-model="prefs.push" />
        </label>
        <label class="flex items-start justify-between gap-4">
          <span>
            <span class="block text-sm font-medium">{{ t('automations.emailPref') }}</span>
            <span class="mt-0.5 block text-sm text-muted-foreground">{{ t('automations.emailBody') }}</span>
          </span>
          <Switch v-model="prefs.email" />
        </label>
        <div class="rounded-lg border border-border p-3">
          <label class="flex items-start justify-between gap-4">
            <span>
              <span class="block text-sm font-medium">{{ t('automations.quietHours') }}</span>
              <span class="mt-0.5 block text-sm text-muted-foreground">{{ t('automations.quietBody') }}</span>
            </span>
            <Switch v-model="prefs.quietHours.enabled" />
          </label>
          <div class="mt-3 grid gap-3 sm:grid-cols-3">
            <label>
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.quietStart') }}</span>
              <Input v-model="prefs.quietHours.start" type="time" />
            </label>
            <label>
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.quietEnd') }}</span>
              <Input v-model="prefs.quietHours.end" type="time" />
            </label>
            <label>
              <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.timezone') }}</span>
              <Input v-model="prefs.quietHours.timezone" :placeholder="t('automations.timezoneHint')" />
            </label>
          </div>
        </div>
      </div>

      <div class="mt-5 flex flex-wrap items-center gap-2">
        <Button :loading="savingPrefs" @click="savePrefs">{{ t('automations.savePreferences') }}</Button>
        <Button variant="secondary" @click="enablePush"><BellRing /> {{ t('automations.enablePush') }}</Button>
        <Button variant="ghost" @click="testMe">{{ t('automations.sendTestToMe') }}</Button>
        <span class="text-sm text-muted-foreground">{{ t('automations.pushDevices', { count: prefs.pushDevices }, prefs.pushDevices) }}</span>
      </div>
      <p v-if="pushState" class="mt-2 text-sm text-muted-foreground">{{ pushState }}</p>
    </section>

    <CalendarFeedCard />

    <Dialog v-model:open="open" :title="editing ? t('common.edit') : t('automations.addDestination')" size="lg">
      <form class="flex flex-col gap-3" @submit.prevent="save">
        <label>
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.name') }}</span>
          <Input v-model="form.name" required />
        </label>
        <label>
          <span class="mb-1.5 block text-[13px] font-medium">{{ t('automations.service') }}</span>
          <select
            v-model="form.provider"
            class="h-9 w-full rounded-lg border border-input bg-background px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20"
          >
            <option v-for="provider in providers.data.value" :key="provider.id" :value="provider.id">{{ providerLabel(provider.id) }}</option>
          </select>
        </label>
        <label v-for="key in configKeys" :key="key">
          <span class="mb-1.5 block text-[13px] font-medium">{{ labelFor(key) }}</span>
          <textarea
            v-if="key === 'bodyTemplate'"
            v-model="form.config[key]"
            rows="3"
            class="w-full rounded-lg border border-input bg-background px-2.5 py-2 font-mono text-xs shadow-xs outline-none"
          />
          <Input v-else v-model="form.config[key]" />
        </label>
        <label v-for="key in secretKeys" :key="key">
          <span class="mb-1.5 block text-[13px] font-medium">{{ labelFor(key) }}</span>
          <Input v-model="form.secrets[key]" type="password" autocomplete="new-password" :placeholder="editing?.secretFields.includes(key) ? t('automations.secretSet') : ''" />
        </label>
        <label class="flex items-center justify-between gap-3 text-sm">
          {{ t('settings.on') }}
          <Switch v-model="form.enabled" />
        </label>
        <div class="mt-2 flex justify-end gap-2">
          <Button type="button" variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
          <Button type="submit" :loading="saving">{{ t('common.save') }}</Button>
        </div>
      </form>
    </Dialog>
  </div>
</template>
