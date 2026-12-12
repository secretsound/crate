<script setup lang="ts">
import { Fingerprint, Lock } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import { useQuery } from '@tanstack/vue-query'
import { ak } from '@/queries/access'
import { cancelReauth, markFresh, reauthOpen } from '@/lib/reauth'
import { errorMessage } from '@/lib/notify'
import { getPasskey, supportsPasskeys } from '@/lib/webauthn'

const { t } = useI18n()
const password = ref('')
const busy = ref(false)
const error = ref('')
const passkeys = useQuery({ queryKey: ak.passkeys, queryFn: api.passkeys.list, enabled: reauthOpen, staleTime: 60_000 })
const hasPasskey = computed(() => supportsPasskeys() && (passkeys.data.value?.items.length ?? 0) > 0)

const open = computed({
  get: () => reauthOpen.value,
  set: (v) => {
    if (!v) cancelReauth()
  },
})

watch(reauthOpen, (v) => {
  if (v) {
    password.value = ''
    error.value = ''
  }
})

async function done(validUntil: string) {
  markFresh(validUntil)
  reauthOpen.value = false
}

async function submit() {
  if (!password.value) return
  busy.value = true
  error.value = ''
  try {
    await done((await api.reauth.password(password.value)).validUntil)
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function usePasskey() {
  busy.value = true
  error.value = ''
  try {
    const begin = await api.passkeys.reauthBegin()
    const credential = await getPasskey(begin.options)
    await done((await api.passkeys.reauthFinish(begin.session, credential)).validUntil)
  } catch (err) {
    if ((err as Error)?.name !== 'NotAllowedError') error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('access.reauth.title')" :description="t('access.reauth.body')" size="sm">
    <form id="reauth-form" class="grid gap-3" @submit.prevent="submit">
      <div v-if="error" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">{{ error }}</div>
      <div class="grid gap-1.5">
        <Label for="reauth-password">{{ t('access.reauth.password') }}</Label>
        <Input id="reauth-password" v-model="password" type="password" autocomplete="current-password" data-testid="reauth-password" />
      </div>
      <Button v-if="hasPasskey" type="button" variant="outline" :disabled="busy" data-testid="reauth-passkey" @click="usePasskey">
        <Fingerprint /> {{ t('access.reauth.usePasskey') }}
      </Button>
    </form>
    <template #footer>
      <Button variant="ghost" @click="cancelReauth">{{ t('common.cancel') }}</Button>
      <Button type="submit" form="reauth-form" :disabled="busy || !password" data-testid="reauth-submit"><Lock /> {{ t('access.reauth.confirm') }}</Button>
    </template>
  </Dialog>
</template>
