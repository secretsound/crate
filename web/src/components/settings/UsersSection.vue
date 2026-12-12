<script setup lang="ts">
import { AlertCircle, UserPlus } from '@lucide/vue'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Avatar from '@/components/ui/Avatar.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import { qk, useMe } from '@/queries'
import { errorMessage, notifySuccess } from '@/lib/notify'

const { t } = useI18n()
const qc = useQueryClient()
const me = useMe()
const users = useQuery({ queryKey: qk.users, queryFn: async () => (await api.users.list()).items })

const open = ref(false)
const form = ref({ displayName: '', username: '', password: '', admin: false })
const touched = ref(false)
const busy = ref(false)
const error = ref('')
const errors = computed(() => ({
  username: !form.value.username.trim() ? t('setup.usernameRequired') : '',
  password: form.value.password.length < 8 ? t('setup.passwordShort') : '',
}))

function start() {
  form.value = { displayName: '', username: '', password: '', admin: false }
  touched.value = false
  error.value = ''
  open.value = true
}

async function submit() {
  touched.value = true
  if (errors.value.username || errors.value.password) return
  busy.value = true
  error.value = ''
  try {
    const user = await api.users.create({
      username: form.value.username.trim(),
      password: form.value.password,
      displayName: form.value.displayName.trim() || undefined,
      role: form.value.admin ? 'admin' : 'member',
    })
    await qc.invalidateQueries({ queryKey: qk.users })
    open.value = false
    notifySuccess(t('settings.userCreated', { name: user.displayName || user.username }))
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-users">
    <div class="flex items-start gap-4">
      <div class="min-w-0 flex-1">
        <h2 id="s-users" class="text-[15px] font-semibold tracking-tight">{{ t('settings.users') }}</h2>
        <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.usersBody') }}</p>
      </div>
      <Button variant="outline" size="sm" @click="start"><UserPlus /> {{ t('settings.addUser') }}</Button>
    </div>

    <ul class="mt-4 divide-y divide-border rounded-lg border border-border">
      <template v-if="users.isPending.value">
        <li v-for="i in 2" :key="i" class="flex items-center gap-3 px-3 py-3"><Skeleton class="size-8 rounded-full" /><Skeleton class="h-4 w-40" /></li>
      </template>
      <li v-for="u in users.data.value" v-else :key="u.id" class="flex items-center gap-3 px-3 py-2.5">
        <Avatar :name="u.displayName || u.username" class="size-8 text-xs" />
        <div class="min-w-0 flex-1">
          <div class="truncate text-sm font-medium">
            {{ u.displayName || u.username }}
            <span v-if="u.id === me.data.value?.id" class="text-xs font-normal text-muted-foreground">· {{ t('settings.you') }}</span>
          </div>
          <div class="truncate text-xs text-muted-foreground">{{ u.username }}<template v-if="u.email"> · {{ u.email }}</template></div>
        </div>
        <Badge :variant="u.role === 'admin' ? 'accent' : 'neutral'">{{ t(`settings.roles.${u.role}`) }}</Badge>
      </li>
    </ul>

    <Dialog v-model:open="open" :title="t('settings.addUserTitle')" :description="t('settings.addUserBody')" size="sm">
      <form id="add-user-form" class="grid gap-3" novalidate @submit.prevent="submit">
        <div v-if="error" role="alert" class="flex items-start gap-2 rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">
          <AlertCircle class="mt-0.5 size-4 shrink-0" /> {{ error }}
        </div>
        <div class="grid gap-1.5">
          <Label for="nu-name">{{ t('setup.displayName') }}</Label>
          <Input id="nu-name" v-model="form.displayName" autocomplete="off" />
        </div>
        <div class="grid gap-1.5">
          <Label for="nu-username">{{ t('setup.username') }}</Label>
          <Input id="nu-username" v-model="form.username" autocomplete="off" autocapitalize="none" spellcheck="false" :invalid="touched && !!errors.username" />
          <p v-if="touched && errors.username" class="text-xs text-destructive">{{ errors.username }}</p>
        </div>
        <div class="grid gap-1.5">
          <Label for="nu-password">{{ t('setup.password') }}</Label>
          <Input id="nu-password" v-model="form.password" type="password" autocomplete="new-password" :invalid="touched && !!errors.password" />
          <p v-if="touched && errors.password" class="text-xs text-destructive">{{ errors.password }}</p>
        </div>
        <label class="flex items-center gap-2 text-sm">
          <Checkbox :model-value="form.admin" @update:model-value="form.admin = $event === true" />
          {{ t('settings.makeAdmin') }}
        </label>
      </form>
      <template #footer>
        <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
        <Button type="submit" form="add-user-form" :loading="busy">{{ t('common.create') }}</Button>
      </template>
    </Dialog>
  </section>
</template>
