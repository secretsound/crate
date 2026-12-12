<script setup lang="ts">
import { Copy, KeyRound } from '@lucide/vue'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { ApiToken } from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { qk } from '@/queries'
import { formatDate } from '@/lib/format'
import { notify, notifyError } from '@/lib/notify'

const { t, locale } = useI18n()
const qc = useQueryClient()
const tokens = useQuery({ queryKey: qk.tokens, queryFn: async () => (await api.tokens.list()).items })

const name = ref('')
const scope = ref<'read' | 'write'>('read')
const busy = ref(false)
const created = ref<string | null>(null)

async function create() {
  if (!name.value.trim()) return
  busy.value = true
  try {
    const tok = await api.tokens.create({ name: name.value.trim(), scope: scope.value })
    created.value = tok.token
    name.value = ''
    await qc.invalidateQueries({ queryKey: qk.tokens })
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  } finally {
    busy.value = false
  }
}

async function revoke(tok: ApiToken) {
  try {
    await api.tokens.remove(tok.id)
    qc.setQueryData<ApiToken[]>(qk.tokens, (old) => old?.filter((x) => x.id !== tok.id))
    notify(t('settings.tokenRevoked'))
  } catch (err) {
    notifyError(t('common.somethingWrong'), err)
  }
}

async function copy() {
  if (!created.value) return
  await navigator.clipboard?.writeText(created.value)
  notify(t('toasts.copied'))
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-tokens">
    <h2 id="s-tokens" class="text-[15px] font-semibold tracking-tight">{{ t('tokens.createTitle') }}</h2>
    <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.tokensBody') }}</p>

    <form class="mt-4 flex flex-col gap-2 sm:flex-row sm:items-end" @submit.prevent="create">
      <div class="grid flex-1 gap-1.5">
        <Label for="token-name">{{ t('settings.tokenName') }}</Label>
        <Input id="token-name" v-model="name" maxlength="100" :placeholder="t('settings.tokenNamePlaceholder')" />
      </div>
      <div class="grid gap-1.5">
        <Label for="token-scope">{{ t('settings.tokenScope') }}</Label>
        <select id="token-scope" v-model="scope" class="h-9 rounded-lg border border-input bg-background px-2.5 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20">
          <option value="read">{{ t('settings.tokenScopeRead') }}</option>
          <option value="write">{{ t('settings.tokenScopeWrite') }}</option>
        </select>
      </div>
      <Button type="submit" variant="outline" :loading="busy" :disabled="!name.trim()">{{ t('settings.createToken') }}</Button>
    </form>

    <div v-if="created" role="status" class="mt-3 rounded-lg border border-ring/40 bg-primary-soft p-3">
      <p class="text-[13px]">{{ t('settings.tokenCreated') }}</p>
      <div class="mt-2 flex items-center gap-2">
        <code class="min-w-0 flex-1 truncate rounded-md bg-background px-2 py-1.5 font-mono text-xs select-all" data-token>{{ created }}</code>
        <Button size="sm" variant="outline" @click="copy"><Copy /> {{ t('document.copyText') }}</Button>
        <Button size="sm" variant="ghost" @click="created = null">{{ t('common.done') }}</Button>
      </div>
    </div>

    <ul class="mt-4 divide-y divide-border rounded-lg border border-border">
      <template v-if="tokens.isPending.value">
        <li v-for="i in 2" :key="i" class="flex items-center gap-3 px-3 py-3"><Skeleton class="h-4 w-48" /></li>
      </template>
      <li v-else-if="!tokens.data.value?.length" class="px-3 py-3 text-sm text-muted-foreground">{{ t('settings.noTokens') }}</li>
      <li v-for="tok in tokens.data.value" v-else :key="tok.id" class="flex items-center gap-3 px-3 py-2.5">
        <KeyRound class="size-4 shrink-0 text-muted-foreground" />
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium">
            {{ tok.name }} <span class="font-mono text-xs font-normal text-muted-foreground">{{ tok.prefix }}…</span>
            <span class="text-xs font-normal text-muted-foreground"> · {{ tok.scope === 'write' ? t('settings.tokenScopeWrite') : t('settings.tokenScopeRead') }}</span>
          </div>
          <div class="truncate text-xs text-muted-foreground">
            {{
              t('settings.tokenMeta', {
                created: formatDate(tok.createdAt, locale),
                used: tok.lastUsedAt ? t('settings.tokenLastUsed', { date: formatDate(tok.lastUsedAt, locale) }) : t('settings.tokenNeverUsed'),
              })
            }}
          </div>
        </div>
        <Button size="sm" variant="destructive-ghost" @click="revoke(tok)">{{ t('settings.revoke') }}</Button>
      </li>
    </ul>
  </section>
</template>
