<script setup lang="ts">
import { Fingerprint, Trash2 } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDate } from '@/lib/format'
import { errorMessage, notifyError, notifySuccess } from '@/lib/notify'
import { createPasskey, supportsPasskeys } from '@/lib/webauthn'
import { usePasskeys } from '@/queries/access'

/** Settings > Account: register and remove passkeys (WebAuthn). */
const { t, locale } = useI18n()
const passkeys = usePasskeys()
const supported = supportsPasskeys()
const name = ref('')
const busy = ref(false)
const error = ref('')

async function add() {
  busy.value = true
  error.value = ''
  try {
    const begin = await api.passkeys.registerBegin()
    const credential = await createPasskey(begin.options)
    await api.passkeys.registerFinish(begin.session, name.value.trim() || t('access.passkeys.defaultName'), credential)
    name.value = ''
    await passkeys.refetch()
    notifySuccess(t('access.passkeys.added'))
  } catch (err) {
    if (!(err instanceof DOMException && err.name === 'NotAllowedError')) error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function remove(id: string) {
  try {
    await api.passkeys.remove(id)
    await passkeys.refetch()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-passkeys" data-testid="passkeys-section">
    <h2 id="s-passkeys" class="text-[15px] font-semibold tracking-tight">{{ t('access.passkeys.title') }}</h2>
    <p class="mt-0.5 text-sm text-muted-foreground">{{ t('access.passkeys.body') }}</p>

    <div v-if="passkeys.isPending.value" class="mt-4"><Skeleton class="h-10" /></div>
    <ul v-else-if="passkeys.data.value?.length" class="mt-4 divide-y divide-border rounded-lg border border-border">
      <li v-for="p in passkeys.data.value" :key="p.id" class="flex items-center gap-3 px-3 py-2.5">
        <Fingerprint class="size-4 shrink-0 text-muted-foreground" />
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium">{{ p.name }}</div>
          <div class="text-xs text-muted-foreground">
            {{ t('access.passkeys.createdOn', { date: formatDate(p.createdAt, locale) }) }} ·
            {{ p.lastUsedAt ? t('access.passkeys.lastUsed', { date: formatDate(p.lastUsedAt, locale) }) : t('access.passkeys.neverUsed') }}
          </div>
        </div>
        <Button variant="ghost" size="icon-sm" :aria-label="t('access.passkeys.remove')" @click="remove(p.id)"><Trash2 /></Button>
      </li>
    </ul>
    <p v-else class="mt-4 text-sm text-muted-foreground">{{ t('access.passkeys.none') }}</p>

    <p v-if="!supported" class="mt-4 text-sm text-muted-foreground">{{ t('access.passkeys.unsupported') }}</p>
    <form v-else class="mt-4 flex flex-wrap items-end gap-3" @submit.prevent="add">
      <div class="grid min-w-48 flex-1 gap-1.5">
        <Label for="passkey-name">{{ t('access.passkeys.name') }}</Label>
        <Input id="passkey-name" v-model="name" :placeholder="t('access.passkeys.defaultName')" autocomplete="off" />
      </div>
      <Button type="submit" :loading="busy" data-testid="add-passkey"><Fingerprint /> {{ t('access.passkeys.add') }}</Button>
    </form>
    <p v-if="error" role="alert" class="mt-3 text-sm text-destructive">{{ error }}</p>
  </section>
</template>
