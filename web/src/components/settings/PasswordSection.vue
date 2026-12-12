<script setup lang="ts">
import { AlertCircle } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import { errorMessage, notifySuccess } from '@/lib/notify'

const { t } = useI18n()
const form = ref({ current: '', next: '', confirm: '' })
const touched = ref(false)
const busy = ref(false)
const error = ref('')

const errors = computed(() => ({
  next: form.value.next.length < 8 ? t('setup.passwordShort') : '',
  confirm: form.value.confirm !== form.value.next ? t('setup.passwordMismatch') : '',
}))

async function submit() {
  touched.value = true
  error.value = ''
  if (!form.value.current || errors.value.next || errors.value.confirm) return
  busy.value = true
  try {
    await api.auth.changePassword({ currentPassword: form.value.current, newPassword: form.value.next })
    form.value = { current: '', next: '', confirm: '' }
    touched.value = false
    notifySuccess(t('settings.passwordChanged'))
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-password">
    <h2 id="s-password" class="text-[15px] font-semibold tracking-tight">{{ t('settings.password') }}</h2>
    <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.passwordBody') }}</p>
    <form class="mt-4 grid gap-3 sm:max-w-sm" novalidate @submit.prevent="submit">
      <div v-if="error" role="alert" class="flex items-start gap-2 rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">
        <AlertCircle class="mt-0.5 size-4 shrink-0" /> {{ error }}
      </div>
      <!-- lets password managers associate the change with the right account -->
      <input type="text" autocomplete="username" class="hidden" aria-hidden="true" tabindex="-1" />
      <div class="grid gap-1.5">
        <Label for="pw-current">{{ t('settings.currentPassword') }}</Label>
        <Input id="pw-current" v-model="form.current" type="password" autocomplete="current-password" :invalid="touched && !form.current" />
      </div>
      <div class="grid gap-1.5">
        <Label for="pw-new">{{ t('settings.newPassword') }}</Label>
        <Input id="pw-new" v-model="form.next" type="password" autocomplete="new-password" :invalid="touched && !!errors.next" />
        <p v-if="touched && errors.next" class="text-xs text-destructive">{{ errors.next }}</p>
      </div>
      <div class="grid gap-1.5">
        <Label for="pw-confirm">{{ t('settings.confirmPassword') }}</Label>
        <Input id="pw-confirm" v-model="form.confirm" type="password" autocomplete="new-password" :invalid="touched && !!errors.confirm" />
        <p v-if="touched && errors.confirm" class="text-xs text-destructive">{{ errors.confirm }}</p>
      </div>
      <div>
        <Button type="submit" variant="outline" :loading="busy">{{ t('settings.changePassword') }}</Button>
      </div>
    </form>
  </section>
</template>
