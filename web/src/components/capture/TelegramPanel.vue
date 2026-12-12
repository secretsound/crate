<script setup lang="ts">
import { MessageCircle, Plus, Trash2 } from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { notify, notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { ck, useTelegram } from '@/queries/capture'
import NativeSelect from './NativeSelect.vue'

/** The "Chat bot" card: a Telegram bot that files photos and documents. */
const { t } = useI18n()
const state = useTelegram()
const users = useQuery({ queryKey: ['users'], queryFn: () => api.users.list(), select: (d) => d.items })

const token = ref('')
const busy = ref(false)
const tgId = ref('')
const label = ref('')
const userId = ref('')

const cfg = computed(() => state.data.value?.config)
const allowed = computed(() => state.data.value?.allowed ?? [])
const userOptions = computed(() => (users.data.value ?? []).map((u) => ({ value: u.id, label: u.displayName || u.username })))
const idValid = computed(() => /^-?\d{1,18}$/.test(tgId.value.trim()) && tgId.value.trim() !== '0')

async function put(body: { token?: string; enabled?: boolean }) {
  busy.value = true
  try {
    queryClient.setQueryData(ck.telegram, await api.telegram.put(body))
    token.value = ''
    notify(t('sources.saved'))
  } catch (err) {
    notifyError(t('capture.telegram.saveFailed'), err)
    await queryClient.invalidateQueries({ queryKey: ck.telegram })
  } finally {
    busy.value = false
  }
}

async function clearToken() {
  try {
    queryClient.setQueryData(ck.telegram, await api.telegram.clearToken())
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}

async function add() {
  if (!idValid.value) return
  const owner = userId.value || userOptions.value[0]?.value
  if (!owner) return
  busy.value = true
  try {
    await api.telegram.addAllowed({ telegramId: Number(tgId.value.trim()), label: label.value.trim(), userId: owner })
    await queryClient.invalidateQueries({ queryKey: ck.telegram })
    tgId.value = ''
    label.value = ''
  } catch (err) {
    notifyError(t('capture.telegram.addFailed'), err)
  } finally {
    busy.value = false
  }
}

async function remove(id: string) {
  try {
    await api.telegram.removeAllowed(id)
    await queryClient.invalidateQueries({ queryKey: ck.telegram })
  } catch (err) {
    notifyError(t('sources.failed'), err)
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="tg-h" data-testid="telegram-card">
    <div class="flex items-start justify-between gap-4">
      <div class="min-w-0">
        <h2 id="tg-h" class="flex items-center gap-2 text-[15px] font-semibold tracking-tight">
          <MessageCircle class="size-4 text-muted-foreground" /> {{ t('capture.telegram.title') }}
          <Badge v-if="cfg?.enabled && !cfg.lastError" variant="success">{{ cfg.botUsername ? `@${cfg.botUsername}` : t('capture.telegram.running') }}</Badge>
        </h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('capture.telegram.body') }}</p>
      </div>
      <Switch
        :model-value="!!cfg?.enabled"
        :disabled="!cfg?.hasToken || busy"
        :aria-label="t('capture.telegram.enable')"
        @update:model-value="put({ enabled: $event })"
      />
    </div>

    <Skeleton v-if="state.isPending.value" class="mt-4 h-24 w-full" />
    <template v-else>
      <p v-if="cfg?.lastError" class="mt-3 rounded-lg border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm text-destructive" role="alert">
        {{ cfg.lastError }}
      </p>

      <form class="mt-4 flex flex-col gap-1.5" @submit.prevent="put({ token: token.trim() })">
        <Label for="tg-token">{{ t('capture.telegram.token') }}</Label>
        <div class="flex gap-2">
          <Input
            id="tg-token"
            v-model="token"
            type="password"
            autocomplete="off"
            class="font-mono text-xs"
            :placeholder="cfg?.hasToken ? t('capture.telegram.tokenSet') : t('capture.telegram.tokenPlaceholder')"
          />
          <Button type="submit" variant="outline" class="shrink-0" :disabled="!token.trim()" :loading="busy">{{ t('common.save') }}</Button>
          <Button v-if="cfg?.hasToken" type="button" variant="destructive-ghost" class="shrink-0" @click="clearToken">{{ t('capture.telegram.removeToken') }}</Button>
        </div>
        <p class="text-xs text-muted-foreground">{{ t('capture.telegram.tokenHint') }}</p>
      </form>

      <div class="mt-5">
        <h3 class="text-sm font-semibold">{{ t('capture.telegram.allowed') }}</h3>
        <p class="mt-0.5 text-xs text-muted-foreground">{{ t('capture.telegram.allowedHint') }}</p>
        <ul v-if="allowed.length" class="mt-2 divide-y divide-border rounded-lg border border-border">
          <li v-for="a in allowed" :key="a.id" class="flex items-center justify-between gap-3 px-3 py-2" data-testid="telegram-allowed">
            <div class="min-w-0">
              <p class="truncate text-sm font-medium">{{ a.label || a.telegramId }}</p>
              <p class="truncate text-xs text-muted-foreground"><span class="font-mono">{{ a.telegramId }}</span> → {{ a.username }}</p>
            </div>
            <Button variant="destructive-ghost" size="icon-sm" :aria-label="t('common.delete')" @click="remove(a.id)"><Trash2 /></Button>
          </li>
        </ul>
        <p v-else class="mt-2 text-sm text-muted-foreground">{{ t('capture.telegram.noneAllowed') }}</p>

        <form class="mt-3 grid gap-2 sm:grid-cols-[1fr_1fr_1fr_auto]" @submit.prevent="add">
          <Input v-model="tgId" inputmode="numeric" :aria-label="t('capture.telegram.chatId')" :placeholder="t('capture.telegram.chatId')" class="font-mono text-xs" />
          <Input v-model="label" :aria-label="t('capture.telegram.labelField')" :placeholder="t('capture.telegram.labelField')" maxlength="60" />
          <NativeSelect :model-value="userId || userOptions[0]?.value" @update:model-value="userId = $event ?? ''" :options="userOptions" :aria-label="t('capture.telegram.crateUser')" />
          <Button type="submit" variant="outline" :disabled="!idValid" :loading="busy"><Plus /> {{ t('capture.telegram.add') }}</Button>
        </form>
      </div>

      <p class="mt-4 text-xs text-muted-foreground">{{ t('capture.telegram.commands') }}</p>
    </template>
  </section>
</template>
