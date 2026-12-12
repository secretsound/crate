<script setup lang="ts">
import { AlertCircle, Check, CircleCheck, Copy, Lock, LogIn, Plus, ShieldAlert, Trash2 } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { SSODiscovery, SSORole, SSOView } from '@/api'
import PageHeader from '@/components/common/PageHeader.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { errorMessage, notify, notifySuccess } from '@/lib/notify'
import { useSaveSSO, useSpaces, useSSOSettings } from '@/queries/access'

/** Admin > Single sign-on: OpenID Connect provider, accounts and sign-in behaviour. */
const { t } = useI18n()
const settings = useSSOSettings()
const save = useSaveSSO()
const spaces = useSpaces(true)

const roles: SSORole[] = ['owner', 'adult', 'teen', 'guest']
const view = computed<SSOView | undefined>(() => settings.data.value)

const form = ref<api.SSOConfig>({
  enabled: false,
  name: '',
  issuer: '',
  clientId: '',
  scopes: [],
  publicUrl: '',
  caFile: '',
  usernameClaim: '',
  emailClaim: '',
  nameClaim: '',
  groupsClaim: '',
  autoProvision: true,
  defaultRole: 'adult',
  defaultSpaceId: '',
  groupRoles: [],
  syncRoles: false,
  requiredGroup: '',
  allowedDomains: [],
  linkByEmail: false,
  disablePassword: false,
  skipLoginPage: false,
  rpLogout: false,
})
const scopesText = ref('')
const domainsText = ref('')
const secret = ref('')
const clearSecret = ref(false)
const error = ref('')
const copied = ref(false)

function load(v: SSOView) {
  form.value = {
    enabled: v.enabled,
    name: v.name,
    issuer: v.issuer,
    clientId: v.clientId,
    scopes: [...v.scopes],
    publicUrl: v.publicUrl,
    caFile: v.caFile,
    usernameClaim: v.usernameClaim,
    emailClaim: v.emailClaim,
    nameClaim: v.nameClaim,
    groupsClaim: v.groupsClaim,
    autoProvision: v.autoProvision,
    defaultRole: v.defaultRole,
    defaultSpaceId: v.defaultSpaceId,
    groupRoles: v.groupRoles.map((g) => ({ ...g })),
    syncRoles: v.syncRoles,
    requiredGroup: v.requiredGroup,
    allowedDomains: [...v.allowedDomains],
    linkByEmail: v.linkByEmail,
    disablePassword: v.disablePassword,
    skipLoginPage: v.skipLoginPage,
    rpLogout: v.rpLogout,
  }
  scopesText.value = v.scopes.join(' ')
  domainsText.value = v.allowedDomains.join(', ')
  secret.value = ''
  clearSecret.value = false
}
watch(view, (v) => v && load(v), { immediate: true })

const locked = (field: string) => !!view.value?.locked.includes(field)
const anyLocked = computed(() => !!view.value?.locked.length)
const configured = computed(() => !!(view.value?.issuer && view.value?.clientId))
const status = computed(() => (view.value?.active ? 'active' : configured.value ? 'off' : 'empty'))
const statusVariant = { active: 'success', off: 'neutral', empty: 'warning' } as const

const redirectUrl = computed(() => view.value?.redirectUrl ?? '')
async function copy() {
  try {
    await navigator.clipboard.writeText(redirectUrl.value)
    copied.value = true
    notify(t('toasts.copied'))
    setTimeout(() => (copied.value = false), 2000)
  } catch {
    // clipboard blocked: the field is selectable
  }
}

// ---- discovery test
const testing = ref(false)
const test = ref<{ ok: true; discovery: SSODiscovery } | { ok: false; error: string } | null>(null)
async function runTest() {
  testing.value = true
  test.value = null
  try {
    test.value = await api.sso.test({ issuer: form.value.issuer, caFile: form.value.caFile })
  } catch (err) {
    test.value = { ok: false, error: errorMessage(err) }
  } finally {
    testing.value = false
  }
}

// ---- group mappings
function addGroup() {
  form.value.groupRoles.push({ group: '', role: 'adult' })
}
function removeGroup(i: number) {
  form.value.groupRoles.splice(i, 1)
}
function suggestGroups() {
  form.value.groupRoles = [
    { group: 'crate-admins', role: 'owner' },
    { group: 'crate-family', role: 'adult' },
    { group: 'crate-teens', role: 'teen' },
    { group: 'crate-guests', role: 'guest' },
  ]
  form.value.syncRoles = true
}

// ---- password sign-in guard
const passwordSwitchOff = computed(() => {
  const v = view.value
  if (!v || locked('disablePassword')) return true
  // Already on: it can always be turned back off. Otherwise an owner's SSO session is required.
  return !v.disablePassword && !v.canDisablePassword
})
const guardNeeded = computed(() => !!view.value && !view.value.disablePassword && !view.value.canDisablePassword && !locked('disablePassword'))

async function submit() {
  error.value = ''
  const body: api.SSOWrite = {
    ...form.value,
    scopes: scopesText.value.split(/[\s,]+/).filter(Boolean),
    allowedDomains: domainsText.value.split(/[\s,;]+/).filter(Boolean),
    groupRoles: form.value.groupRoles.filter((g) => g.group.trim()),
    clientSecret: secret.value || undefined,
    clearClientSecret: clearSecret.value || undefined,
  }
  try {
    await save.mutateAsync(body)
    notifySuccess(t('sso.saved'))
  } catch (err) {
    error.value = err instanceof api.ApiError && err.code === 'sso_session_required' ? t('sso.passwordGuardError') : errorMessage(err)
  }
}

const field = 'h-9'
const selectClass = 'h-9 w-full rounded-lg border border-input bg-background px-3 text-sm disabled:opacity-60'
const card = 'rounded-xl border border-border bg-card p-5 shadow-xs'
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8" data-testid="sso-page">
    <PageHeader :title="t('sso.title')" :subtitle="t('sso.subtitle')">
      <Badge v-if="view" :variant="statusVariant[status]" data-testid="sso-status">{{ t(`sso.status.${status}`) }}</Badge>
      <Button :loading="save.isPending.value" :disabled="!view" data-testid="sso-save" @click="submit">{{ t('common.save') }}</Button>
    </PageHeader>

    <div v-if="settings.isPending.value" class="space-y-3"><Skeleton v-for="i in 3" :key="i" class="h-32 rounded-xl" /></div>
    <p v-else-if="settings.isError.value" role="alert" class="text-sm text-destructive">{{ errorMessage(settings.error.value) }}</p>

    <form v-else-if="view" class="grid gap-4" novalidate @submit.prevent="submit">
      <div v-if="error" role="alert" class="flex items-start gap-2 rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive" data-testid="sso-error">
        <AlertCircle class="mt-0.5 size-4 shrink-0" /> {{ error }}
      </div>
      <div v-if="anyLocked" class="flex items-start gap-2 rounded-lg bg-warning-soft px-3 py-2.5 text-sm text-warning" data-testid="sso-locked-note">
        <Lock class="mt-0.5 size-4 shrink-0" /> {{ t('sso.lockedNote') }}
      </div>

      <!-- Step 1: redirect URL, always visible because the provider needs it first -->
      <section :class="card" aria-labelledby="sso-redirect">
        <div class="flex items-start gap-3">
          <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><LogIn class="size-4" /></div>
          <div class="min-w-0 flex-1">
            <h2 id="sso-redirect" class="text-[15px] font-semibold tracking-tight">{{ t('sso.redirectTitle') }}</h2>
            <p class="mt-0.5 text-sm text-muted-foreground">{{ t('sso.redirectBody') }}</p>
          </div>
        </div>
        <div class="mt-4 flex items-center gap-2">
          <Input :model-value="redirectUrl" readonly class="font-mono text-xs" :aria-label="t('sso.redirectTitle')" data-testid="sso-redirect-url" @focus="($event.target as HTMLInputElement).select()" />
          <Button type="button" variant="outline" data-testid="sso-copy" @click="copy"><component :is="copied ? Check : Copy" /> {{ t('access.share.copy') }}</Button>
        </div>
        <ol v-if="status === 'empty'" class="mt-4 list-decimal space-y-1 pl-5 text-sm text-muted-foreground" data-testid="sso-empty">
          <li>{{ t('sso.steps.create') }}</li>
          <li>{{ t('sso.steps.paste') }}</li>
          <li>{{ t('sso.steps.fill') }}</li>
          <li>{{ t('sso.steps.test') }}</li>
        </ol>
      </section>

      <!-- Provider -->
      <section :class="card" aria-labelledby="sso-provider">
        <h2 id="sso-provider" class="text-[15px] font-semibold tracking-tight">{{ t('sso.providerTitle') }}</h2>
        <div class="mt-4 grid gap-4">
          <label class="flex items-center justify-between gap-3 text-sm">
            <span>
              <span class="block font-medium">{{ t('sso.enabled') }}</span>
              <span class="text-xs text-muted-foreground">{{ t('sso.enabledHint') }}</span>
            </span>
            <Switch id="sso-enabled" v-model="form.enabled" :disabled="locked('enabled')" />
          </label>
          <div class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-1.5">
              <Label for="sso-name">{{ t('sso.name') }}</Label>
              <Input id="sso-name" v-model="form.name" :class="field" :disabled="locked('name')" placeholder="Sign in with Authentik" maxlength="40" />
            </div>
            <div class="grid gap-1.5">
              <Label for="sso-client-id">{{ t('sso.clientId') }}</Label>
              <Input id="sso-client-id" v-model="form.clientId" :class="field" :disabled="locked('clientId')" autocomplete="off" spellcheck="false" />
            </div>
          </div>
          <div class="grid gap-1.5">
            <Label for="sso-issuer">{{ t('sso.issuer') }}</Label>
            <div class="flex items-center gap-2">
              <Input
                id="sso-issuer"
                v-model="form.issuer"
                :class="field"
                :disabled="locked('issuer')"
                placeholder="https://auth.example.com/application/o/crate"
                autocomplete="off"
                spellcheck="false"
                inputmode="url"
              />
              <Button type="button" variant="outline" :loading="testing" :disabled="!form.issuer && !locked('issuer')" data-testid="sso-test" @click="runTest">{{ t('sso.test') }}</Button>
            </div>
            <p class="text-xs text-muted-foreground">{{ t('sso.issuerHint') }}</p>
            <div v-if="test?.ok" class="mt-1 rounded-lg border border-border bg-surface p-3 text-xs" data-testid="sso-test-ok" role="status">
              <div class="mb-2 flex items-center gap-1.5 text-sm font-medium text-success"><CircleCheck class="size-4" /> {{ t('sso.testOk') }}</div>
              <dl class="grid gap-x-3 gap-y-1 sm:grid-cols-[8rem_1fr]">
                <dt class="text-muted-foreground">{{ t('sso.testIssuer') }}</dt>
                <dd class="break-all font-mono">{{ test.discovery.issuer }}</dd>
                <dt class="text-muted-foreground">{{ t('sso.testAuthorize') }}</dt>
                <dd class="break-all font-mono">{{ test.discovery.authorizationEndpoint }}</dd>
                <dt class="text-muted-foreground">{{ t('sso.testToken') }}</dt>
                <dd class="break-all font-mono">{{ test.discovery.tokenEndpoint }}</dd>
                <dt class="text-muted-foreground">{{ t('sso.testUserinfo') }}</dt>
                <dd class="break-all font-mono">{{ test.discovery.userinfoEndpoint || '–' }}</dd>
                <dt class="text-muted-foreground">PKCE</dt>
                <dd>{{ test.discovery.pkce ? t('sso.testPkceYes') : t('sso.testPkceUnknown') }}</dd>
                <dt class="text-muted-foreground">{{ t('sso.testLogout') }}</dt>
                <dd>{{ test.discovery.endSessionEndpoint ? t('sso.testLogoutYes') : t('sso.testLogoutNo') }}</dd>
              </dl>
            </div>
            <div v-else-if="test && !test.ok" class="mt-1 flex items-start gap-2 rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive" role="alert" data-testid="sso-test-fail">
              <AlertCircle class="mt-0.5 size-4 shrink-0" />
              <span class="break-words"><b>{{ t('sso.testFailed') }}</b> {{ test.error }}</span>
            </div>
          </div>
          <div class="grid gap-1.5">
            <Label for="sso-secret">{{ t('sso.clientSecret') }}</Label>
            <Input
              id="sso-secret"
              v-model="secret"
              type="password"
              :class="field"
              :disabled="locked('clientSecret') || clearSecret"
              autocomplete="new-password"
              :placeholder="view.clientSecretSet ? t('sso.secretKept') : t('sso.secretEmpty')"
              data-testid="sso-secret"
            />
            <p class="text-xs text-muted-foreground">
              {{ locked('clientSecret') ? t('sso.secretLocked') : t('sso.secretHint') }}
              <button v-if="view.clientSecretSet && !locked('clientSecret')" type="button" class="ml-1 underline underline-offset-2 hover:text-foreground" @click="clearSecret = !clearSecret">
                {{ clearSecret ? t('sso.secretUndo') : t('sso.secretClear') }}
              </button>
            </p>
          </div>
          <div class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-1.5">
              <Label for="sso-scopes">{{ t('sso.scopes') }}</Label>
              <Input id="sso-scopes" v-model="scopesText" :class="field" :disabled="locked('scopes')" spellcheck="false" placeholder="openid profile email groups" />
            </div>
            <div class="grid gap-1.5">
              <Label for="sso-public-url">{{ t('sso.publicUrl') }}</Label>
              <Input id="sso-public-url" v-model="form.publicUrl" :class="field" :disabled="locked('publicUrl')" placeholder="https://crate.example.com" inputmode="url" />
              <p class="text-xs text-muted-foreground">{{ t('sso.publicUrlHint') }}</p>
            </div>
          </div>
          <div class="grid gap-1.5">
            <Label for="sso-ca">{{ t('sso.caFile') }}</Label>
            <Input id="sso-ca" v-model="form.caFile" :class="field" :disabled="locked('caFile')" placeholder="/certs/home-ca.pem" spellcheck="false" />
            <p class="text-xs text-muted-foreground">{{ t('sso.caFileHint') }}</p>
          </div>
        </div>
      </section>

      <!-- Claims -->
      <section :class="card" aria-labelledby="sso-claims">
        <h2 id="sso-claims" class="text-[15px] font-semibold tracking-tight">{{ t('sso.claimsTitle') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('sso.claimsBody') }}</p>
        <div class="mt-4 grid gap-4 sm:grid-cols-2">
          <div class="grid gap-1.5">
            <Label for="sso-c-user">{{ t('sso.claimUsername') }}</Label>
            <Input id="sso-c-user" v-model="form.usernameClaim" :class="field" :disabled="locked('usernameClaim')" spellcheck="false" />
          </div>
          <div class="grid gap-1.5">
            <Label for="sso-c-email">{{ t('sso.claimEmail') }}</Label>
            <Input id="sso-c-email" v-model="form.emailClaim" :class="field" :disabled="locked('emailClaim')" spellcheck="false" />
          </div>
          <div class="grid gap-1.5">
            <Label for="sso-c-name">{{ t('sso.claimName') }}</Label>
            <Input id="sso-c-name" v-model="form.nameClaim" :class="field" :disabled="locked('nameClaim')" spellcheck="false" />
          </div>
          <div class="grid gap-1.5">
            <Label for="sso-c-groups">{{ t('sso.claimGroups') }}</Label>
            <Input id="sso-c-groups" v-model="form.groupsClaim" :class="field" :disabled="locked('groupsClaim')" spellcheck="false" />
          </div>
        </div>
      </section>

      <!-- Accounts -->
      <section :class="card" aria-labelledby="sso-accounts">
        <h2 id="sso-accounts" class="text-[15px] font-semibold tracking-tight">{{ t('sso.accountsTitle') }}</h2>
        <div class="mt-4 grid gap-4">
          <label class="flex items-center justify-between gap-3 text-sm">
            <span>
              <span class="block font-medium">{{ t('sso.autoProvision') }}</span>
              <span class="text-xs text-muted-foreground">{{ t('sso.autoProvisionHint') }}</span>
            </span>
            <Switch id="sso-auto" v-model="form.autoProvision" :disabled="locked('autoProvision')" />
          </label>
          <div class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-1.5">
              <Label for="sso-role">{{ t('sso.defaultRole') }}</Label>
              <select id="sso-role" v-model="form.defaultRole" :class="selectClass" :disabled="locked('defaultRole')">
                <option v-for="r in roles" :key="r" :value="r">{{ t(`sso.roles.${r}`) }}</option>
              </select>
            </div>
            <div class="grid gap-1.5">
              <Label for="sso-space">{{ t('sso.defaultSpace') }}</Label>
              <select id="sso-space" v-model="form.defaultSpaceId" :class="selectClass">
                <option value="">{{ t('sso.defaultSpaceNone') }}</option>
                <option v-for="s in spaces.data.value?.items ?? []" :key="s.id" :value="s.id">{{ s.name }}</option>
              </select>
            </div>
          </div>

          <div class="grid gap-2 rounded-lg border border-border p-3" data-testid="sso-groups">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <div class="text-sm font-medium">{{ t('sso.groupsTitle') }}</div>
                <p class="text-xs text-muted-foreground">{{ t('sso.groupsBody') }}</p>
              </div>
              <div class="flex gap-2">
                <Button v-if="!form.groupRoles.length" type="button" variant="ghost" size="sm" :disabled="locked('groupRoles')" @click="suggestGroups">{{ t('sso.groupsSuggest') }}</Button>
                <Button type="button" variant="outline" size="sm" :disabled="locked('groupRoles')" data-testid="sso-add-group" @click="addGroup"><Plus /> {{ t('sso.groupsAdd') }}</Button>
              </div>
            </div>
            <ul v-if="form.groupRoles.length" class="grid gap-2">
              <li v-for="(g, i) in form.groupRoles" :key="i" class="flex items-center gap-2">
                <Input v-model="g.group" :class="field" :disabled="locked('groupRoles')" :aria-label="t('sso.groupName')" placeholder="crate-admins" spellcheck="false" />
                <span class="text-muted-foreground" aria-hidden="true">→</span>
                <select v-model="g.role" :class="[selectClass, 'max-w-36']" :disabled="locked('groupRoles')" :aria-label="t('sso.defaultRole')">
                  <option v-for="r in roles" :key="r" :value="r">{{ t(`sso.roles.${r}`) }}</option>
                </select>
                <Button type="button" variant="ghost" size="icon-sm" :disabled="locked('groupRoles')" :aria-label="t('common.delete')" @click="removeGroup(i)"><Trash2 /></Button>
              </li>
            </ul>
            <label class="flex items-center justify-between gap-3 pt-1 text-sm">
              <span>
                <span class="block">{{ t('sso.syncRoles') }}</span>
                <span class="text-xs text-muted-foreground">{{ t('sso.syncRolesHint') }}</span>
              </span>
              <Switch id="sso-sync" v-model="form.syncRoles" :disabled="locked('syncRoles')" />
            </label>
          </div>

          <div class="grid gap-4 sm:grid-cols-2">
            <div class="grid gap-1.5">
              <Label for="sso-domains">{{ t('sso.allowedDomains') }}</Label>
              <Input id="sso-domains" v-model="domainsText" :class="field" :disabled="locked('allowedDomains')" placeholder="example.com, family.example" spellcheck="false" />
              <p class="text-xs text-muted-foreground">{{ t('sso.allowedDomainsHint') }}</p>
            </div>
            <div class="grid gap-1.5">
              <Label for="sso-required">{{ t('sso.requiredGroup') }}</Label>
              <Input id="sso-required" v-model="form.requiredGroup" :class="field" :disabled="locked('requiredGroup')" placeholder="crate-users" spellcheck="false" />
              <p class="text-xs text-muted-foreground">{{ t('sso.requiredGroupHint') }}</p>
            </div>
          </div>

          <label class="flex items-center justify-between gap-3 text-sm">
            <span>
              <span class="block font-medium">{{ t('sso.linkByEmail') }}</span>
              <span class="text-xs text-muted-foreground">{{ t('sso.linkByEmailHint') }}</span>
            </span>
            <Switch id="sso-link" v-model="form.linkByEmail" :disabled="locked('linkByEmail')" />
          </label>
        </div>
      </section>

      <!-- Sign-in behaviour -->
      <section :class="card" aria-labelledby="sso-behaviour">
        <h2 id="sso-behaviour" class="text-[15px] font-semibold tracking-tight">{{ t('sso.behaviourTitle') }}</h2>
        <div class="mt-4 grid gap-4">
          <label class="flex items-center justify-between gap-3 text-sm">
            <span>
              <span class="block font-medium">{{ t('sso.skipLogin') }}</span>
              <span class="text-xs text-muted-foreground">{{ t('sso.skipLoginHint') }}</span>
            </span>
            <Switch id="sso-skip" v-model="form.skipLoginPage" :disabled="locked('skipLoginPage')" />
          </label>
          <label class="flex items-center justify-between gap-3 text-sm">
            <span>
              <span class="block font-medium">{{ t('sso.rpLogout') }}</span>
              <span class="text-xs text-muted-foreground">{{ t('sso.rpLogoutHint') }}</span>
            </span>
            <Switch id="sso-rp" v-model="form.rpLogout" :disabled="locked('rpLogout')" />
          </label>

          <div class="rounded-lg border border-border p-3" data-testid="sso-password-guard">
            <label class="flex items-center justify-between gap-3 text-sm">
              <span>
                <span class="block font-medium">{{ t('sso.disablePassword') }}</span>
                <span class="text-xs text-muted-foreground">{{ t('sso.disablePasswordHint') }}</span>
              </span>
              <Switch id="sso-nopw" v-model="form.disablePassword" :disabled="passwordSwitchOff" data-testid="sso-disable-password" />
            </label>
            <p v-if="guardNeeded" class="mt-2 flex items-start gap-2 text-xs text-muted-foreground" data-testid="sso-guard-hint">
              <ShieldAlert class="mt-0.5 size-3.5 shrink-0" /> {{ t('sso.passwordGuard') }}
            </p>
            <p v-if="view.forcePassword" class="mt-2 flex items-start gap-2 text-xs text-warning" data-testid="sso-force-password">
              <AlertCircle class="mt-0.5 size-3.5 shrink-0" /> {{ t('sso.forcePassword') }}
            </p>
            <p class="mt-2 text-xs text-muted-foreground">{{ t('sso.breakGlass') }}</p>
          </div>
        </div>
      </section>

      <div class="flex justify-end">
        <Button type="submit" :loading="save.isPending.value">{{ t('common.save') }}</Button>
      </div>
    </form>
  </div>
</template>
