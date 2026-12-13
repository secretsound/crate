<script setup lang="ts">
import { AlertCircle, ArrowRight, Check, FileSearch, FolderTree, LogIn, Smartphone } from '@lucide/vue'
import { computed, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import RestoreBackup from '@/components/system/RestoreBackup.vue'
import UpdateOptIn from '@/components/system/UpdateOptIn.vue'
import { queryClient, qk, useSetupStatus } from '@/queries'
import { errorMessage } from '@/lib/notify'
import { cn } from '@/lib/utils'

const { t } = useI18n()
const router = useRouter()

const step = ref<1 | 2 | 3>(1)
const restoring = ref(false)
const setupStatus = useSetupStatus()
const form = ref({ displayName: '', username: '', email: '', password: '', confirm: '' })
const starterSet = ref(true)
const touched = ref(false)
const busy = ref(false)
const error = ref('')
const nameInput = ref<InstanceType<typeof Input>>()

const errors = computed(() => ({
  username: !form.value.username.trim() ? t('setup.usernameRequired') : '',
  password: form.value.password.length < 8 ? t('setup.passwordShort') : '',
  confirm: form.value.confirm !== form.value.password ? t('setup.passwordMismatch') : '',
}))
const valid = computed(() => !errors.value.username && !errors.value.password && !errors.value.confirm)

const titles = computed(() => ({
  1: restoring.value
    ? { title: t('reliability.restoreTitle'), subtitle: t('reliability.restoreSubtitle') }
    : { title: t('setup.welcomeTitle'), subtitle: t('setup.welcomeBody') },
  2: { title: t('setup.accountTitle'), subtitle: t('setup.accountBody') },
  3: { title: t('setup.doneTitle'), subtitle: t('setup.doneBody') },
}))

const features = [
  { icon: FileSearch, text: 'search.startBody' },
  { icon: FolderTree, text: 'home.checkFolderHint' },
  { icon: Smartphone, text: 'home.checkInstallHint' },
]

async function next() {
  step.value = 2
  await nextTick()
  nameInput.value?.focus()
}

function onNameBlur() {
  if (!form.value.username && form.value.displayName) {
    form.value.username = form.value.displayName.trim().split(/\s+/)[0]!.toLowerCase().replace(/[^a-z0-9._-]/g, '')
  }
}

async function submit() {
  touched.value = true
  if (!valid.value) return
  busy.value = true
  error.value = ''
  try {
    const user = await api.setup.create({
      username: form.value.username.trim(),
      password: form.value.password,
      displayName: form.value.displayName.trim() || undefined,
      email: form.value.email.trim() || undefined,
      starterSet: starterSet.value,
    })
    queryClient.setQueryData(qk.setupStatus, (old: api.SetupStatus | undefined) => ({ version: old?.version ?? '', needsSetup: false }))
    try {
      queryClient.setQueryData(qk.me, await api.auth.me())
    } catch {
      queryClient.setQueryData(qk.me, user)
    }
    step.value = 3
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <AuthLayout :title="titles[step].title" :subtitle="titles[step].subtitle">
    <div v-if="!restoring" class="mb-5 flex items-center justify-center gap-1.5" :aria-label="t('setup.step', { current: step, total: 3 })" role="img">
      <span
        v-for="i in 3"
        :key="i"
        :class="cn('h-1.5 rounded-full transition-all duration-200', i === step ? 'w-6 bg-primary' : i < step ? 'w-1.5 bg-primary/60' : 'w-1.5 bg-border-strong')"
      />
    </div>

    <RestoreBackup v-if="restoring" @back="restoring = false" />

    <div v-else-if="step === 1" class="flex flex-col gap-5">
      <ul class="flex flex-col gap-3">
        <li v-for="f in features" :key="f.text" class="flex items-start gap-3 text-sm">
          <span class="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text">
            <component :is="f.icon" class="size-4" />
          </span>
          <span class="pt-1.5 text-muted-foreground">{{ t(f.text) }}</span>
        </li>
      </ul>
      <Button size="lg" class="w-full" @click="next">{{ t('setup.start') }} <ArrowRight /></Button>
      <Button v-if="setupStatus.data.value?.canRestore !== false" variant="link" class="mx-auto" data-testid="restore-link" @click="restoring = true">{{ t('reliability.restoreLink') }}</Button>
    </div>

    <form v-else-if="step === 2" class="flex flex-col gap-4" novalidate @submit.prevent="submit">
      <div v-if="error" role="alert" class="flex items-start gap-2 rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">
        <AlertCircle class="mt-0.5 size-4 shrink-0" /> {{ error }}
      </div>
      <div class="flex flex-col gap-2">
        <Label for="displayName">{{ t('setup.displayName') }}</Label>
        <Input id="displayName" ref="nameInput" v-model="form.displayName" autocomplete="name" :placeholder="t('setup.displayNamePlaceholder')" class="h-10" @blur="onNameBlur" />
      </div>
      <div class="flex flex-col gap-2">
        <Label for="su-username">{{ t('setup.username') }}</Label>
        <Input
          id="su-username"
          v-model="form.username"
          autocomplete="username"
          autocapitalize="none"
          spellcheck="false"
          class="h-10"
          :invalid="touched && !!errors.username"
          aria-describedby="su-username-err"
        />
        <p v-if="touched && errors.username" id="su-username-err" class="text-xs text-destructive">{{ errors.username }}</p>
      </div>
      <div class="flex flex-col gap-2">
        <Label for="su-email">{{ t('setup.email') }} <span class="font-normal text-muted-foreground">({{ t('common.optional') }})</span></Label>
        <Input id="su-email" v-model="form.email" type="email" autocomplete="email" class="h-10" />
      </div>
      <div class="flex flex-col gap-2">
        <Label for="su-password">{{ t('setup.password') }}</Label>
        <Input
          id="su-password"
          v-model="form.password"
          type="password"
          autocomplete="new-password"
          class="h-10"
          :invalid="touched && !!errors.password"
          aria-describedby="su-password-hint"
        />
        <p id="su-password-hint" :class="cn('text-xs', touched && errors.password ? 'text-destructive' : 'text-muted-foreground')">
          {{ touched && errors.password ? errors.password : t('setup.passwordHint') }}
        </p>
      </div>
      <div class="flex flex-col gap-2">
        <Label for="su-confirm">{{ t('setup.confirmPassword') }}</Label>
        <Input
          id="su-confirm"
          v-model="form.confirm"
          type="password"
          autocomplete="new-password"
          class="h-10"
          :invalid="touched && !!errors.confirm"
          aria-describedby="su-confirm-err"
        />
        <p v-if="touched && errors.confirm" id="su-confirm-err" class="text-xs text-destructive">{{ errors.confirm }}</p>
      </div>
      <label class="flex items-start gap-2.5 text-sm" for="starter-set">
        <Checkbox id="starter-set" v-model="starterSet" class="mt-0.5" data-testid="setup-starter-set" />
        <span>
          <span class="font-medium">{{ t('setup.starterSet') }}</span>
          <span class="mt-0.5 block text-xs text-muted-foreground">{{ t('setup.starterSetHint') }}</span>
        </span>
      </label>
      <Button type="submit" size="lg" class="mt-1 w-full" :loading="busy">{{ t('setup.create') }}</Button>
    </form>

    <div v-else class="flex flex-col items-center gap-5 text-center">
      <div class="flex size-12 items-center justify-center rounded-full bg-success-soft text-success">
        <Check class="size-6" stroke-width="2.5" />
      </div>
      <UpdateOptIn />
      <div class="flex w-full items-start gap-3 rounded-xl border border-border bg-surface p-3 text-left" data-testid="setup-sso">
        <span class="flex size-8 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><LogIn class="size-4" /></span>
        <div class="min-w-0 flex-1">
          <div class="text-sm font-medium">{{ t('sso.setupTitle') }}</div>
          <p class="mt-0.5 text-xs text-muted-foreground">{{ t('sso.setupBody') }}</p>
          <Button variant="link" size="sm" class="mt-1 h-auto p-0" data-testid="setup-sso-link" @click="router.replace('/admin/sso')">{{ t('sso.setupAction') }} <ArrowRight /></Button>
        </div>
      </div>
      <Button size="lg" class="w-full" @click="router.replace('/')">{{ t('setup.openCrate') }} <ArrowRight /></Button>
    </div>
  </AuthLayout>
</template>
