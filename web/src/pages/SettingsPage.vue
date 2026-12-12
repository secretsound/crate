<script setup lang="ts">
import { Check, CheckCircle2, Monitor, Moon, Smartphone, Sun, Workflow, XCircle } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import Avatar from '@/components/ui/Avatar.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import AISection from '@/components/settings/AISection.vue'
import PasswordSection from '@/components/settings/PasswordSection.vue'
import TokensSection from '@/components/settings/TokensSection.vue'
import UsersSection from '@/components/settings/UsersSection.vue'
import { useMe, useSystemStatus } from '@/queries'
import { ACCENTS, ACCENT_SWATCH } from '@/lib/palette'
import { formatDate } from '@/lib/format'
import { cn } from '@/lib/utils'
import { usePreferences, type Theme } from '@/stores/preferences'
import { installPrompt, isStandalone, promptInstall } from '@/pwa'

const { t, locale } = useI18n()
const router = useRouter()
const prefs = usePreferences()
const me = useMe()
const isAdmin = computed(() => me.data.value?.role === 'admin')
const system = useSystemStatus(isAdmin)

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
        <h2 id="s-account" class="text-[15px] font-semibold tracking-tight">{{ t('settings.account') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.accountBody') }}</p>
        <div v-if="me.data.value" class="mt-4 flex items-center gap-3">
          <Avatar :name="me.data.value.displayName || me.data.value.username" class="size-11 text-sm" />
          <div class="min-w-0 flex-1">
            <div class="truncate font-medium">{{ me.data.value.displayName || me.data.value.username }}</div>
            <div class="truncate text-sm text-muted-foreground">
              {{ me.data.value.username }}<template v-if="me.data.value.email"> · {{ me.data.value.email }}</template>
            </div>
          </div>
          <Badge :variant="me.data.value.role === 'admin' ? 'accent' : 'neutral'">{{ t(`settings.roles.${me.data.value.role}`) }}</Badge>
        </div>
        <p v-if="me.data.value" class="mt-3 text-xs text-muted-foreground">
          {{ t('settings.memberSince') }} {{ formatDate(me.data.value.createdAt, locale) }}
        </p>
      </section>

      <section v-if="isAdmin" class="flex items-start gap-4 rounded-xl border border-border bg-card p-5 shadow-xs">
        <div class="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary-soft text-primary-text"><Workflow class="size-4" /></div>
        <div class="min-w-0 flex-1">
          <h2 class="text-[15px] font-semibold tracking-tight">{{ t('settings.automations') }}</h2>
          <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.automationsBody') }}</p>
          <Button class="mt-3" variant="secondary" @click="router.push('/automations')">{{ t('settings.openAutomations') }}</Button>
        </div>
      </section>

      <AISection v-if="isAdmin" />
      <PasswordSection />
      <TokensSection />
      <UsersSection v-if="isAdmin" />

      <!-- System -->
      <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-system">
        <h2 id="s-system" class="text-[15px] font-semibold tracking-tight">{{ t('settings.system') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ isAdmin ? t('settings.systemBody') : t('settings.adminOnly') }}</p>
        <dl v-if="isAdmin" class="mt-4 divide-y divide-border text-sm">
          <template v-if="system.data.value">
            <div class="flex items-center justify-between py-2.5">
              <dt class="text-muted-foreground">{{ t('settings.version') }}</dt>
              <dd class="font-mono text-[13px]">{{ system.data.value.version }}</dd>
            </div>
            <div class="flex items-center justify-between py-2.5">
              <dt class="text-muted-foreground">{{ t('settings.database') }}</dt>
              <dd>{{ system.data.value.database }}</dd>
            </div>
            <div class="flex items-center justify-between py-2.5">
              <dt class="text-muted-foreground">{{ t('settings.ocr') }}</dt>
              <dd class="flex items-center gap-1.5">
                <CheckCircle2 v-if="system.data.value.ocrAvailable" class="size-4 text-success" />
                <XCircle v-else class="size-4 text-destructive" />
                {{ system.data.value.ocrAvailable ? t('settings.available') : t('settings.unavailable') }}
              </dd>
            </div>
            <div class="flex items-center justify-between py-2.5">
              <dt class="text-muted-foreground">{{ t('settings.thumbnails') }}</dt>
              <dd class="flex items-center gap-1.5">
                <CheckCircle2 v-if="system.data.value.thumbnailerAvailable" class="size-4 text-success" />
                <XCircle v-else class="size-4 text-destructive" />
                {{ system.data.value.thumbnailerAvailable ? t('settings.available') : t('settings.unavailable') }}
              </dd>
            </div>
            <div class="flex items-center justify-between gap-4 py-2.5">
              <dt class="text-muted-foreground">{{ t('settings.queue') }}</dt>
              <dd class="text-right tabular">{{ t('settings.queueDetail', system.data.value.queue) }}</dd>
            </div>
            <div class="flex items-center justify-between py-2.5">
              <dt class="text-muted-foreground">{{ t('settings.lowResource') }}</dt>
              <dd>{{ system.data.value.lowResource ? t('settings.on') : t('settings.off') }}</dd>
            </div>
          </template>
          <template v-else>
            <div v-for="i in 5" :key="i" class="flex justify-between py-3"><Skeleton class="h-4 w-32" /><Skeleton class="h-4 w-24" /></div>
          </template>
        </dl>
      </section>
    </div>
  </div>
</template>
