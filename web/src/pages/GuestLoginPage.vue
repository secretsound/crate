<script setup lang="ts">
import { MailCheck } from '@lucide/vue'
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import * as api from '@/api'
import { setActiveSpaceFilter } from '@/api/access'
import AuthLayout from '@/components/layout/AuthLayout.vue'
import Button from '@/components/ui/Button.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { errorMessage } from '@/lib/notify'
import { qk, queryClient } from '@/queries'

/** Landing page of the one-time sign-in link emailed to an advisor or guest. */
const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const error = ref('')

onMounted(async () => {
  try {
    const user = await api.guests.login(String(route.params.token || ''))
    queryClient.clear()
    queryClient.setQueryData(qk.me, user)
    setActiveSpaceFilter(null)
    await router.replace({ name: 'documents' })
  } catch (err) {
    error.value = errorMessage(err)
  }
})
</script>

<template>
  <AuthLayout :title="t('access.guestLogin.title')" :subtitle="error ? undefined : t('access.guestLogin.body')">
    <div v-if="error" class="grid gap-4 text-center" data-testid="guest-login-error">
      <p role="alert" class="text-sm text-destructive">{{ error }}</p>
      <p class="text-sm text-muted-foreground">{{ t('access.guestLogin.expired') }}</p>
      <Button variant="outline" @click="router.push('/login')">{{ t('auth.signIn') }}</Button>
    </div>
    <div v-else class="flex flex-col items-center gap-3 py-4 text-muted-foreground">
      <MailCheck class="size-6" />
      <Spinner class="size-4" />
    </div>
  </AuthLayout>
</template>
