<script setup lang="ts">
import { DropdownMenuRoot, DropdownMenuSeparator, DropdownMenuTrigger } from 'reka-ui'
import { AlertCircle, KeyRound, MoreHorizontal, Pencil, ShieldCheck, User as UserIcon, UserCheck, UserPlus, UserX } from '@lucide/vue'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { AdminUser, FamilyRole, UserPatch } from '@/api'
import Avatar from '@/components/ui/Avatar.vue'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/DropdownMenuItem.vue'
import { menuSeparatorClass } from '@/components/ui/menu-styles'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import { qk, useMe } from '@/queries'
import { formatDate } from '@/lib/format'
import { errorMessage, notifyError, notifySuccess } from '@/lib/notify'

const { t, locale } = useI18n()
const qc = useQueryClient()
const me = useMe()
// Same cache shape as the automations pages, which share this key.
const users = useQuery({ queryKey: qk.users, queryFn: api.users.list, staleTime: 60_000 })
const list = computed(() => users.data.value?.items ?? [])
const name = (u: AdminUser) => u.displayName || u.username
const assignable: FamilyRole[] = ['owner', 'adult', 'teen']
const familyRoleOf = (u: AdminUser): FamilyRole => u.familyRole ?? (u.role === 'admin' ? 'owner' : 'adult')

// --- add user ---
const addOpen = ref(false)
const form = ref<{ displayName: string; username: string; email: string; password: string; familyRole: Exclude<FamilyRole, 'guest'> }>({ displayName: '', username: '', email: '', password: '', familyRole: 'adult' })
const touched = ref(false)
const busy = ref(false)
const error = ref('')
const errors = computed(() => ({
  username: !form.value.username.trim() ? t('setup.usernameRequired') : '',
  password: form.value.password.length < 8 ? t('setup.passwordShort') : '',
}))

function startAdd() {
  form.value = { displayName: '', username: '', email: '', password: '', familyRole: 'adult' }
  touched.value = false
  error.value = ''
  addOpen.value = true
}

async function submitAdd() {
  touched.value = true
  if (errors.value.username || errors.value.password) return
  busy.value = true
  error.value = ''
  try {
    const user = await api.users.create({
      username: form.value.username.trim(),
      password: form.value.password,
      displayName: form.value.displayName.trim() || undefined,
      email: form.value.email.trim() || undefined,
      role: form.value.familyRole === 'owner' ? 'admin' : 'member',
      familyRole: form.value.familyRole,
    })
    await qc.invalidateQueries({ queryKey: qk.users })
    addOpen.value = false
    notifySuccess(t('settings.userCreated', { name: name(user) }))
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

// --- row actions ---
async function update(u: AdminUser, patch: UserPatch) {
  try {
    await api.users.update(u.id, patch)
    await qc.invalidateQueries({ queryKey: qk.users })
    notifySuccess(t('admin.updated', { name: name(u) }))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

const disableTarget = ref<AdminUser | null>(null)
const disableOpen = computed({
  get: () => !!disableTarget.value,
  set: (v) => {
    if (!v) disableTarget.value = null
  },
})
async function confirmDisable() {
  const u = disableTarget.value
  disableTarget.value = null
  if (u) await update(u, { disabled: true })
}

const editTarget = ref<AdminUser | null>(null)
const editForm = ref({ displayName: '', username: '', email: '' })
const editBusy = ref(false)
const editError = ref('')
const editOpen = computed({
  get: () => !!editTarget.value,
  set: (v) => {
    if (!v) editTarget.value = null
  },
})
function startEdit(u: AdminUser) {
  editForm.value = { displayName: u.displayName, username: u.username, email: u.email }
  editError.value = ''
  editTarget.value = u
}
async function submitEdit() {
  const u = editTarget.value
  const displayName = editForm.value.displayName.trim()
  const username = editForm.value.username.trim()
  const email = editForm.value.email.trim()
  if (!u || !displayName || !username) {
    editError.value = t('settings.profile.incomplete')
    return
  }
  editBusy.value = true
  editError.value = ''
  try {
    await api.users.update(u.id, { displayName, username, email })
    await qc.invalidateQueries({ queryKey: qk.users })
    if (u.id === me.data.value?.id) await qc.invalidateQueries({ queryKey: qk.me })
    editTarget.value = null
    notifySuccess(t('admin.updated', { name: displayName || username }))
  } catch (err) {
    editError.value = errorMessage(err)
  } finally {
    editBusy.value = false
  }
}

const resetTarget = ref<AdminUser | null>(null)
const resetPassword = ref('')
const resetTouched = ref(false)
const resetBusy = ref(false)
const resetOpen = computed({
  get: () => !!resetTarget.value,
  set: (v) => {
    if (!v) resetTarget.value = null
  },
})
function startReset(u: AdminUser) {
  resetPassword.value = ''
  resetTouched.value = false
  resetTarget.value = u
}
async function submitReset() {
  resetTouched.value = true
  const u = resetTarget.value
  if (!u || resetPassword.value.length < 8) return
  resetBusy.value = true
  try {
    await api.users.resetPassword(u.id, resetPassword.value)
    resetTarget.value = null
    notifySuccess(t('admin.passwordReset', { name: name(u) }))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    resetBusy.value = false
  }
}
</script>

<template>
  <div class="mx-auto w-full max-w-5xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('admin.usersTitle')" :subtitle="t('admin.usersSubtitle')">
      <Button data-testid="add-user" @click="startAdd"><UserPlus /> {{ t('admin.addUser') }}</Button>
    </PageHeader>

    <div class="overflow-x-auto rounded-xl border border-border bg-card shadow-xs">
      <table class="w-full text-left text-sm">
        <thead class="text-xs text-muted-foreground">
          <tr class="border-b border-border">
            <th class="px-4 py-2.5 font-medium">{{ t('admin.user') }}</th>
            <th class="px-3 py-2.5 font-medium">{{ t('admin.role') }}</th>
            <th class="px-3 py-2.5 font-medium max-sm:hidden">{{ t('admin.status') }}</th>
            <th class="px-3 py-2.5 font-medium max-md:hidden">{{ t('admin.created') }}</th>
            <th class="w-12 px-3 py-2.5"><span class="sr-only">{{ t('common.moreActions') }}</span></th>
          </tr>
        </thead>
        <tbody>
          <template v-if="users.isPending.value">
            <tr v-for="i in 3" :key="i" class="border-b border-border last:border-0">
              <td class="px-4 py-3" colspan="5"><div class="flex items-center gap-3"><Skeleton class="size-8 rounded-full" /><Skeleton class="h-4 w-48" /></div></td>
            </tr>
          </template>
          <tr
            v-for="u in list"
            v-else
            :key="u.id"
            class="border-b border-border last:border-0"
            :class="u.disabled && 'text-muted-foreground'"
            :data-testid="`user-row-${u.username}`"
          >
            <td class="px-4 py-2.5">
              <div class="flex min-w-0 items-center gap-3">
                <Avatar :name="name(u)" :class="['size-8 text-xs', u.disabled && 'opacity-50']" />
                <div class="min-w-0">
                  <div class="truncate font-medium">
                    {{ name(u) }}
                    <span v-if="u.id === me.data.value?.id" class="text-xs font-normal text-muted-foreground">· {{ t('settings.you') }}</span>
                  </div>
                  <div class="truncate text-xs text-muted-foreground">{{ u.username }}<template v-if="u.email"> · {{ u.email }}</template></div>
                </div>
              </div>
            </td>
            <td class="px-3 py-2.5">
              <select
                v-if="familyRoleOf(u) !== 'guest'"
                :value="familyRoleOf(u)"
                :aria-label="t('access.roles.roleFor', { name: name(u) })"
                class="h-8 rounded-lg border border-input bg-background px-2 text-sm"
                :data-testid="`role-${u.username}`"
                @change="update(u, { familyRole: ($event.target as HTMLSelectElement).value as 'owner' | 'adult' | 'teen' })"
              >
                <option v-for="r in assignable" :key="r" :value="r">{{ t(`access.roles.${r}`) }}</option>
              </select>
              <Badge v-else variant="warning">{{ t('access.roles.guest') }}</Badge>
            </td>
            <td class="px-3 py-2.5 max-sm:hidden">
              <Badge :variant="u.disabled ? 'destructive' : 'success'">{{ u.disabled ? t('admin.disabled') : t('admin.active') }}</Badge>
            </td>
            <td class="px-3 py-2.5 text-xs text-muted-foreground tabular max-md:hidden">{{ formatDate(u.createdAt, locale) }}</td>
            <td class="px-3 py-2.5 text-right">
              <DropdownMenuRoot>
                <DropdownMenuTrigger as-child>
                  <Button variant="ghost" size="icon-sm" :aria-label="t('admin.actions', { name: name(u) })">
                    <MoreHorizontal class="size-4" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end">
                  <DropdownMenuItem @select="startEdit(u)"> <Pencil /> {{ t('admin.editProfile') }} </DropdownMenuItem>
                  <DropdownMenuItem v-if="u.role !== 'admin'" @select="update(u, { role: 'admin' })">
                    <ShieldCheck /> {{ t('admin.makeAdmin') }}
                  </DropdownMenuItem>
                  <DropdownMenuItem v-else @select="update(u, { role: 'member' })">
                    <UserIcon /> {{ t('admin.makeMember') }}
                  </DropdownMenuItem>
                  <DropdownMenuItem @select="startReset(u)"> <KeyRound /> {{ t('admin.resetPassword') }} </DropdownMenuItem>
                  <template v-if="u.id !== me.data.value?.id">
                    <DropdownMenuSeparator :class="menuSeparatorClass" />
                    <DropdownMenuItem v-if="u.disabled" @select="update(u, { disabled: false })">
                      <UserCheck /> {{ t('admin.enable') }}
                    </DropdownMenuItem>
                    <DropdownMenuItem v-else destructive @select="disableTarget = u"> <UserX /> {{ t('admin.disable') }} </DropdownMenuItem>
                  </template>
                </DropdownMenuContent>
              </DropdownMenuRoot>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <Dialog v-model:open="addOpen" :title="t('settings.addUserTitle')" :description="t('settings.addUserBody')" size="sm">
      <form id="add-user-form" class="grid gap-3" novalidate @submit.prevent="submitAdd">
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
          <Label for="nu-email">{{ t('setup.email') }} <span class="font-normal text-muted-foreground">({{ t('common.optional') }})</span></Label>
          <Input id="nu-email" v-model="form.email" type="email" autocomplete="off" />
        </div>
        <div class="grid gap-1.5">
          <Label for="nu-password">{{ t('setup.password') }}</Label>
          <Input id="nu-password" v-model="form.password" type="password" autocomplete="new-password" :invalid="touched && !!errors.password" />
          <p v-if="touched && errors.password" class="text-xs text-destructive">{{ errors.password }}</p>
        </div>
        <div class="grid gap-1.5">
          <Label for="nu-role">{{ t('access.roles.label') }}</Label>
          <select id="nu-role" v-model="form.familyRole" class="h-9 rounded-lg border border-input bg-background px-3 text-sm" data-testid="new-user-role">
            <option v-for="r in assignable" :key="r" :value="r">{{ t(`access.roles.${r}`) }}</option>
          </select>
          <p class="text-xs text-muted-foreground">{{ t(`access.roles.${form.familyRole}Hint`) }}</p>
        </div>
      </form>
      <template #footer>
        <Button variant="ghost" @click="addOpen = false">{{ t('common.cancel') }}</Button>
        <Button type="submit" form="add-user-form" :loading="busy">{{ t('common.create') }}</Button>
      </template>
    </Dialog>

    <Dialog
      v-model:open="editOpen"
      :title="t('admin.editProfileTitle', { name: editTarget ? name(editTarget) : '' })"
      :description="t('admin.editProfileBody')"
      size="sm"
    >
      <form id="edit-user-form" class="grid gap-3" novalidate @submit.prevent="submitEdit">
        <p v-if="editError" role="alert" class="rounded-lg bg-destructive-soft px-3 py-2 text-sm text-destructive">{{ editError }}</p>
        <div class="grid gap-1.5">
          <Label for="eu-name">{{ t('settings.profile.name') }}</Label>
          <Input id="eu-name" v-model="editForm.displayName" autocomplete="off" />
        </div>
        <div class="grid gap-1.5">
          <Label for="eu-username">{{ t('settings.profile.username') }}</Label>
          <Input id="eu-username" v-model="editForm.username" autocomplete="off" autocapitalize="none" spellcheck="false" />
        </div>
        <div class="grid gap-1.5">
          <Label for="eu-email">{{ t('settings.profile.email') }}</Label>
          <Input id="eu-email" v-model="editForm.email" type="email" autocomplete="off" />
        </div>
      </form>
      <template #footer>
        <Button variant="ghost" @click="editOpen = false">{{ t('common.cancel') }}</Button>
        <Button type="submit" form="edit-user-form" :loading="editBusy">{{ t('common.save') }}</Button>
      </template>
    </Dialog>

    <Dialog
      v-model:open="resetOpen"
      :title="t('admin.resetPasswordTitle', { name: resetTarget ? name(resetTarget) : '' })"
      :description="t('admin.resetPasswordBody')"
      size="sm"
    >
      <form id="reset-password-form" class="grid gap-1.5" novalidate @submit.prevent="submitReset">
        <Label for="rp-password">{{ t('settings.newPassword') }}</Label>
        <Input
          id="rp-password"
          v-model="resetPassword"
          type="password"
          autocomplete="new-password"
          :invalid="resetTouched && resetPassword.length < 8"
        />
        <p v-if="resetTouched && resetPassword.length < 8" class="text-xs text-destructive">{{ t('setup.passwordShort') }}</p>
      </form>
      <template #footer>
        <Button variant="ghost" @click="resetOpen = false">{{ t('common.cancel') }}</Button>
        <Button type="submit" form="reset-password-form" :loading="resetBusy">{{ t('common.save') }}</Button>
      </template>
    </Dialog>

    <Dialog
      v-model:open="disableOpen"
      :title="t('admin.disable')"
      :description="t('admin.disableConfirm', { name: disableTarget ? name(disableTarget) : '' })"
      size="sm"
    >
      <template #footer>
        <Button variant="ghost" @click="disableOpen = false">{{ t('common.cancel') }}</Button>
        <Button variant="destructive" @click="confirmDisable">{{ t('admin.disable') }}</Button>
      </template>
    </Dialog>
  </div>
</template>
