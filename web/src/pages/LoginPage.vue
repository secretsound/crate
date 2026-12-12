<script setup lang="ts">
import { AlertCircle, Fingerprint, LogIn } from '@lucide/vue'
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Spinner from '@/components/ui/Spinner.vue'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import { queryClient, qk } from '@/queries'
import { errorMessage } from '@/lib/notify'
import { getPasskey, supportsPasskeys } from '@/lib/webauthn'
import { loginPlan, safeRedirect, ssoErrorKey } from '@/lib/sso'
import { useProviders } from '@/queries/access'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const username = ref('')
const password = ref('')
const busy = ref(false)
const error = ref('')
const userInput = ref<InstanceType<typeof Input>>()
const expired = computed(() => route.query.expired === '1')

const providers = useProviders()
const plan = computed(() => loginPlan(providers.data.value, route.query))
const ssoError = computed(() => {
  const key = ssoErrorKey(Array.isArray(route.query.sso_error) ? route.query.sso_error[0] : route.query.sso_error)
  return key ? t(key) : ''
})
const ssoBusy = ref(false)

function startSSO() {
  ssoBusy.value = true
  const next = safeRedirect(route.query.redirect)
  window.location.assign(api.sso.loginUrl(next === '/' ? undefined : next))
}

// "Skip the login page" and ?sso=1 leave for the provider right away.
watch(
  () => plan.value.autoRedirect,
  (go) => go && startSSO(),
  { immediate: true },
)

// The field only exists while the password form is shown.
onMounted(() => userInput.value?.focus())

async function submit() {
  if (!username.value || !password.value) return
  busy.value = true
  error.value = ''
  try {
    const user = await api.auth.login({ username: username.value.trim(), password: password.value })
    queryClient.setQueryData(qk.me, user)
    const redirect = safeRedirect(route.query.redirect)
    await router.replace(redirect)
  } catch (err) {
    error.value = err instanceof api.ApiError && (err.status === 401 || err.status === 400) ? t('auth.invalid') : errorMessage(err)
    password.value = ''
  } finally {
    busy.value = false
  }
}

const passkeyOk = supportsPasskeys()
const passkeyBusy = ref(false)

async function signInWithPasskey() {
  passkeyBusy.value = true
  error.value = ''
  try {
    const begin = await api.passkeys.loginBegin()
    const credential = await getPasskey(begin.options)
    const user = await api.passkeys.loginFinish(begin.session, credential)
    queryClient.setQueryData(qk.me, user)
    const redirect = safeRedirect(route.query.redirect)
    await router.replace(redirect)
  } catch (err) {
    // A dismissed browser prompt is not an error worth shouting about.
    if (!(err instanceof DOMException && err.name === 'NotAllowedError')) error.value = errorMessage(err)
  } finally {
    passkeyBusy.value = false
  }
}
</script>

<template>
  <AuthLayout :title="t('auth.signInTitle')" :subtitle="t('auth.signInSubtitle')">
    <div v-if="plan.autoRedirect" class="flex flex-col items-center gap-3 py-6 text-center text-sm text-muted-foreground" role="status" data-testid="sso-redirecting">
      <Spinner class="size-5" />
      {{ t('sso.redirecting', { name: plan.ssoName }) }}
    </div>
    <form v-else class="flex flex-col gap-4" novalidate @submit.prevent="submit">
      <div
        v-if="error || expired || ssoError"
        role="alert"
        class="flex items-start gap-2 rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive"
      >
        <AlertCircle class="mt-0.5 size-4 shrink-0" />
        {{ error || ssoError || t('auth.sessionExpired') }}
      </div>
      <Button v-if="plan.showSSO" type="button" size="lg" :variant="plan.showPassword ? 'outline' : 'primary'" class="w-full" :loading="ssoBusy" data-testid="sso-login" @click="startSSO">
        <LogIn /> {{ plan.ssoName }}
      </Button>
      <div v-if="plan.showSSO && plan.showPassword" class="flex items-center gap-3 text-xs text-muted-foreground" aria-hidden="true">
        <span class="h-px flex-1 bg-border" /> {{ t('sso.or') }} <span class="h-px flex-1 bg-border" />
      </div>
      <div v-if="plan.showPassword" class="flex flex-col gap-2">
        <Label for="username">{{ t('auth.username') }}</Label>
        <Input id="username" ref="userInput" v-model="username" autocomplete="username" autocapitalize="none" spellcheck="false" required class="h-10" />
      </div>
      <div v-if="plan.showPassword" class="flex flex-col gap-2">
        <Label for="password">{{ t('auth.password') }}</Label>
        <Input id="password" v-model="password" type="password" autocomplete="current-password" required class="h-10" :invalid="!!error" />
      </div>
      <Button v-if="plan.showPassword" type="submit" size="lg" class="mt-1 w-full" :loading="busy" :disabled="!username || !password">{{ t('auth.signIn') }}</Button>
      <Button v-if="passkeyOk" type="button" variant="outline" size="lg" class="w-full" :loading="passkeyBusy" data-testid="passkey-login" @click="signInWithPasskey">
        <Fingerprint /> {{ t('access.passkeys.signIn') }}
      </Button>
    </form>
  </AuthLayout>
</template>
