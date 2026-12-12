<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Logo from '@/components/brand/Logo.vue'

defineProps<{ title: string; subtitle?: string }>()
const { t } = useI18n()
</script>

<template>
  <div class="relative flex min-h-dvh flex-col items-center justify-center overflow-hidden bg-surface px-4 py-10">
    <div
      class="pointer-events-none absolute inset-x-0 top-0 h-80 opacity-70"
      style="background: radial-gradient(60% 100% at 50% 0%, var(--primary-soft-strong), transparent)"
      aria-hidden="true"
    />
    <main class="relative w-full max-w-sm">
      <div class="mb-8 flex flex-col items-center text-center">
        <Logo size="lg" :wordmark="false" class="mb-4" />
        <h1 class="text-xl font-semibold tracking-tight">{{ title }}</h1>
        <p v-if="subtitle" class="mt-1.5 text-sm text-muted-foreground">{{ subtitle }}</p>
      </div>
      <div class="rounded-xl border border-border bg-card p-6 shadow-md">
        <slot />
      </div>
      <p class="mt-6 text-center text-xs text-subtle-foreground">{{ t('app.name') }} · {{ t('app.tagline') }}</p>
    </main>
  </div>
</template>
