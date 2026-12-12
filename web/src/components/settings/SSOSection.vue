<script setup lang="ts">
import { CircleCheck, LogIn, Unlink } from '@lucide/vue'
import { useQueryClient } from '@tanstack/vue-query'
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { formatDate } from '@/lib/format'
import { errorMessage, notifyError, notifySuccess } from '@/lib/notify'
import { sk, useIdentities } from '@/queries/access'

/**
 * Settings > Account: the single sign-on identity linked to this account.
 * Linking leaves the browser for the provider and comes back with `?sso=linked`.
 */
const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const qc = useQueryClient()
const identities = useIdentities()

const items = computed(() => identities.data.value?.items ?? [])
const enabled = computed(() => !!identities.data.value?.enabled)
const name = computed(() => identities.data.value?.name || t('sso.defaultName'))
const hasPassword = computed(() => identities.data.value?.hasPassword !== false)
// An account without a password keeps its only way in.
const lastWay = computed(() => !hasPassword.value && items.value.length <= 1)

const result = computed(() => {
  const v = route.query.sso
  return v === 'linked' || v === 'already_linked' ? v : null
})
const banner = ref(result.value)
onMounted(() => {
  if (result.value === 'linked') void qc.invalidateQueries({ queryKey: sk.identities })
  // Drop the flag so a reload does not repeat the message.
  if (result.value) void router.replace({ query: { ...route.query, sso: undefined } })
})

function link() {
  window.location.assign(api.sso.linkUrl())
}

async function unlink(id: string) {
  try {
    await api.sso.unlink(id)
    await identities.refetch()
    notifySuccess(t('sso.account.unlinked'))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <section v-if="enabled || items.length" class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-sso" data-testid="sso-section">
    <h2 id="s-sso" class="text-[15px] font-semibold tracking-tight">{{ t('sso.account.title') }}</h2>
    <p class="mt-0.5 text-sm text-muted-foreground">{{ t('sso.account.body') }}</p>

    <p v-if="banner" role="status" class="mt-3 flex items-start gap-2 rounded-lg bg-success-soft px-3 py-2.5 text-sm text-success" data-testid="sso-link-banner">
      <CircleCheck class="mt-0.5 size-4 shrink-0" />
      {{ banner === 'linked' ? t('sso.account.linked') : t('sso.account.alreadyLinked') }}
    </p>

    <div v-if="identities.isPending.value" class="mt-4"><Skeleton class="h-10" /></div>
    <p v-else-if="identities.isError.value" role="alert" class="mt-4 text-sm text-destructive">{{ errorMessage(identities.error.value) }}</p>
    <ul v-else-if="items.length" class="mt-4 divide-y divide-border rounded-lg border border-border">
      <li v-for="i in items" :key="i.id" class="flex items-center gap-3 px-3 py-2.5" data-testid="sso-identity">
        <LogIn class="size-4 shrink-0 text-muted-foreground" />
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium">{{ i.email || name }}</div>
          <div class="truncate text-xs text-muted-foreground">
            {{ i.issuer }} ·
            {{ i.lastLoginAt ? t('sso.account.lastLogin', { date: formatDate(i.lastLoginAt, locale) }) : t('sso.account.neverLogin') }}
          </div>
        </div>
        <Button variant="ghost" size="sm" :disabled="lastWay" :title="lastWay ? t('sso.account.lastWay') : undefined" data-testid="sso-unlink" @click="unlink(i.id)">
          <Unlink /> {{ t('sso.account.unlink') }}
        </Button>
      </li>
    </ul>
    <p v-else class="mt-4 text-sm text-muted-foreground">{{ t('sso.account.none') }}</p>

    <p v-if="lastWay" class="mt-3 text-xs text-muted-foreground">{{ t('sso.account.lastWay') }}</p>
    <div v-if="enabled && !items.length" class="mt-4">
      <Button data-testid="sso-link" @click="link"><LogIn /> {{ t('sso.account.link') }}</Button>
    </div>
  </section>
</template>
