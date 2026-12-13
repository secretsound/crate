<script setup lang="ts">
import { Check, Monitor, Moon, Smartphone, Sun } from '@lucide/vue'
import { useQueryClient } from '@tanstack/vue-query'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Avatar from '@/components/ui/Avatar.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import PasswordSection from '@/components/settings/PasswordSection.vue'
import PasskeysSection from '@/components/settings/PasskeysSection.vue'
import SSOSection from '@/components/settings/SSOSection.vue'
import { qk, useMe } from '@/queries'
import { ACCENTS, ACCENT_SWATCH } from '@/lib/palette'
import { formatDate } from '@/lib/format'
import { errorMessage, notifySuccess } from '@/lib/notify'
import { cn } from '@/lib/utils'
import { usePreferences, type Theme } from '@/stores/preferences'
import { installPrompt, isStandalone, promptInstall } from '@/pwa'

const { t, locale } = useI18n()
const prefs = usePreferences()
const me = useMe()
const qc = useQueryClient()

const profile = ref({ displayName: '', username: '', email: '', currentPassword: '' })
const profileBusy = ref(false)
const profileError = ref('')
const profileTouched = ref(false)
watch(
  () => me.data.value,
  (u) => {
    if (!u) return
    profile.value.displayName = u.displayName
    profile.value.username = u.username
    profile.value.email = u.email
  },
  { immediate: true },
)
const usernameChanged = computed(
  () => me.data.value != null && profile.value.username.trim().toLowerCase() !== me.data.value.username.toLowerCase(),
)
const usernameOk = computed(() => /^[A-Za-z0-9][A-Za-z0-9._@-]{0,63}$/.test(profile.value.username.trim()))
const emailOk = computed(() => !profile.value.email.trim() || profile.value.email.includes('@'))
const nameOk = computed(() => {
  const name = profile.value.displayName.trim()
  return name.length > 0 && name.length <= 128
})

async function saveProfile() {
  profileTouched.value = true
  profileError.value = ''
  if (!nameOk.value || !usernameOk.value || !emailOk.value) return
  if (usernameChanged.value && !profile.value.currentPassword) {
    profileError.value = t('settings.profile.passwordRequired')
    return
  }
  profileBusy.value = true
  try {
    const user = await api.auth.updateProfile({
      displayName: profile.value.displayName.trim(),
      email: profile.value.email.trim(),
      username: profile.value.username.trim(),
      currentPassword: usernameChanged.value ? profile.value.currentPassword : undefined,
    })
    qc.setQueryData(qk.me, user)
    profile.value.currentPassword = ''
    profileTouched.value = false
    notifySuccess(t('settings.profile.saved'))
  } catch (err) {
    profileError.value = errorMessage(err)
  } finally {
    profileBusy.value = false
  }
}

const themes: { value: Theme; icon: typeof Sun; label: string }[] = [
  { value: 'light', icon: Sun, label: 'topbar.themeLight' },
  { value: 'dark', icon: Moon, label: 'topbar.themeDark' },
  { value: 'system', icon: Monitor, label: 'topbar.themeSystem' },
]
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('settings.title')" />

    <div class="flex flex-col gap-6">
      <!-- Appearance -->
      <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-appearance">
        <h2 id="s-appearance" class="text-[15px] font-semibold tracking-tight">{{ t('settings.appearance') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.appearanceBody') }}</p>

        <h3 class="mt-5 mb-2 text-[13px] font-medium">{{ t('settings.theme') }}</h3>
        <div role="radiogroup" :aria-label="t('settings.theme')" class="grid grid-cols-3 gap-3">
          <button
            v-for="opt in themes"
            :key="opt.value"
            type="button"
            role="radio"
            :aria-checked="prefs.theme === opt.value"
            :class="
              cn(
                'group flex flex-col overflow-hidden rounded-lg border text-left outline-none transition-[border-color,box-shadow] focus-visible:ring-2 focus-visible:ring-ring',
                prefs.theme === opt.value ? 'border-ring ring-2 ring-ring/30' : 'border-border hover:border-border-strong',
              )
            "
            @click="prefs.theme = opt.value"
          >
            <div
              class="flex h-20 gap-1.5 p-2"
              :class="opt.value === 'dark' ? 'bg-zinc-900' : opt.value === 'light' ? 'bg-zinc-100' : 'bg-gradient-to-r from-zinc-100 from-50% to-zinc-900 to-50%'"
              aria-hidden="true"
            >
              <div class="w-1/4 rounded" :class="opt.value === 'dark' ? 'bg-zinc-800' : 'bg-white/80'" />
              <div class="flex flex-1 flex-col gap-1.5 rounded p-1.5" :class="opt.value === 'dark' ? 'bg-zinc-800' : 'bg-white'">
                <div class="h-1.5 w-2/3 rounded-full bg-primary" />
                <div class="h-1.5 w-1/2 rounded-full" :class="opt.value === 'dark' ? 'bg-zinc-600' : 'bg-zinc-200'" />
                <div class="h-1.5 w-3/4 rounded-full" :class="opt.value === 'dark' ? 'bg-zinc-600' : 'bg-zinc-200'" />
              </div>
            </div>
            <div class="flex items-center gap-2 border-t border-border px-3 py-2 text-[13px] font-medium">
              <component :is="opt.icon" class="size-4 text-muted-foreground" />
              {{ t(opt.label) }}
              <Check v-if="prefs.theme === opt.value" class="ml-auto size-4 text-primary-text" />
            </div>
          </button>
        </div>

        <h3 class="mt-5 mb-2 text-[13px] font-medium">{{ t('settings.accent') }}</h3>
        <div role="radiogroup" :aria-label="t('settings.accent')" class="flex flex-wrap gap-2">
          <button
            v-for="a in ACCENTS"
            :key="a"
            type="button"
            role="radio"
            :aria-checked="prefs.accent === a"
            :class="
              cn(
                'flex h-9 items-center gap-2 rounded-lg border pr-3 pl-2 text-[13px] font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring',
                prefs.accent === a ? 'border-ring bg-primary-soft' : 'border-border hover:bg-hover',
              )
            "
            @click="prefs.accent = a"
          >
            <span class="flex size-5 items-center justify-center rounded-full" :style="{ background: ACCENT_SWATCH[a] }">
              <Check v-if="prefs.accent === a" class="size-3 text-white" stroke-width="3" />
            </span>
            {{ t(`settings.accents.${a}`) }}
          </button>
        </div>
      </section>

      <!-- Install -->
      <section v-if="!isStandalone" class="flex items-start gap-4 rounded-xl border border-border bg-card p-5 shadow-xs">
        <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Smartphone class="size-4" /></div>
        <div class="min-w-0 flex-1">
          <h2 class="text-[15px] font-semibold tracking-tight">{{ t('settings.install') }}</h2>
          <p class="mt-0.5 text-sm text-muted-foreground">{{ installPrompt ? t('settings.installBody') : t('home.checkInstallManual') }}</p>
        </div>
        <Button v-if="installPrompt" @click="promptInstall">{{ t('home.checkInstallAction') }}</Button>
      </section>

      <!-- Account -->
      <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-account">
        <div class="flex items-start justify-between gap-3">
          <div>
            <h2 id="s-account" class="text-[15px] font-semibold tracking-tight">{{ t('settings.account') }}</h2>
            <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.accountBody') }}</p>
          </div>
          <Badge v-if="me.data.value" :variant="me.data.value.role === 'admin' ? 'accent' : 'neutral'">{{ t(`settings.roles.${me.data.value.role}`) }}</Badge>
        </div>
        <form v-if="me.data.value" class="mt-4 grid gap-3" novalidate @submit.prevent="saveProfile">
          <div class="flex items-center gap-3">
            <Avatar :name="profile.displayName || profile.username" class="size-11 text-sm" />
            <p class="text-xs text-muted-foreground">{{ t('settings.memberSince') }} {{ formatDate(me.data.value.createdAt, locale) }}</p>
          </div>
          <p v-if="profileError" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2 text-sm text-destructive">{{ profileError }}</p>
          <div class="grid gap-1.5">
            <Label for="profile-name">{{ t('settings.profile.name') }}</Label>
            <Input id="profile-name" v-model="profile.displayName" autocomplete="name" :invalid="profileTouched && !nameOk" />
          </div>
          <div class="grid gap-3 sm:grid-cols-2">
            <div class="grid gap-1.5">
              <Label for="profile-username">{{ t('settings.profile.username') }}</Label>
              <Input id="profile-username" v-model="profile.username" autocomplete="username" autocapitalize="none" spellcheck="false" :invalid="profileTouched && !usernameOk" />
            </div>
            <div class="grid gap-1.5">
              <Label for="profile-email">{{ t('settings.profile.email') }}</Label>
              <Input id="profile-email" v-model="profile.email" type="email" autocomplete="email" :invalid="profileTouched && !emailOk" />
            </div>
          </div>
          <div v-if="usernameChanged" class="grid gap-1.5">
            <Label for="profile-password">{{ t('settings.currentPassword') }}</Label>
            <Input id="profile-password" v-model="profile.currentPassword" type="password" autocomplete="current-password" />
            <p class="text-xs text-muted-foreground">{{ t('settings.profile.passwordHint') }}</p>
          </div>
          <div>
            <Button type="submit" variant="outline" :loading="profileBusy">{{ t('common.save') }}</Button>
          </div>
        </form>
      </section>

      <PasswordSection />
      <PasskeysSection />
      <SSOSection />
    </div>
  </div>
</template>
