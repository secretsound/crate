<script setup lang="ts">
import { AlertCircle, ArchiveRestore, ArrowLeft, Check } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { restoreFromBackup, type SetupStatus } from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import { errorMessage } from '@/lib/notify'
import { queryClient, qk } from '@/queries'

/** First-run "Restore from backup": upload an encrypted archive, then carry on to the login page. */
const emit = defineEmits<{ back: [] }>()
const { t } = useI18n()
const router = useRouter()

const file = ref<File | null>(null)
const passphrase = ref('')
const busy = ref(false)
const error = ref('')
const done = ref<{ documents: number } | null>(null)

function pick(e: Event) {
  file.value = (e.target as HTMLInputElement).files?.[0] ?? null
}

async function submit() {
  if (!file.value || !passphrase.value) return
  busy.value = true
  error.value = ''
  try {
    const res = await restoreFromBackup(file.value, passphrase.value)
    done.value = { documents: res.documents }
    queryClient.setQueryData(qk.setupStatus, (old: SetupStatus | undefined) => ({ version: old?.version ?? '', needsSetup: false }))
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="done" class="flex flex-col items-center gap-4 text-center" role="status">
    <div class="flex size-12 items-center justify-center rounded-full bg-success-soft text-success"><Check class="size-6" stroke-width="2.5" /></div>
    <p class="text-sm text-muted-foreground">{{ t('reliability.restoreDone', { count: done.documents }) }}</p>
    <Button size="lg" class="w-full" @click="router.replace('/login')">{{ t('reliability.restoreContinue') }}</Button>
  </div>
  <form v-else class="flex flex-col gap-4" @submit.prevent="submit">
    <div v-if="error" role="alert" class="flex items-start gap-2 rounded-lg bg-destructive-soft px-3 py-2.5 text-sm text-destructive">
      <AlertCircle class="mt-0.5 size-4 shrink-0" /> {{ error }}
    </div>
    <p class="text-sm text-muted-foreground">{{ t('reliability.restoreBody') }}</p>
    <div class="flex flex-col gap-2">
      <Label for="restore-file">{{ t('reliability.restoreFile') }}</Label>
      <input
        id="restore-file"
        type="file"
        accept=".crbk,application/octet-stream"
        class="block w-full text-sm file:mr-3 file:rounded-lg file:border file:border-border-strong file:bg-background file:px-3 file:py-1.5 file:text-sm file:font-medium hover:file:bg-hover"
        @change="pick"
      />
    </div>
    <div class="flex flex-col gap-2">
      <Label for="restore-pass">{{ t('reliability.passphrase') }}</Label>
      <Input id="restore-pass" v-model="passphrase" type="password" autocomplete="off" class="h-10" />
    </div>
    <Button type="submit" size="lg" class="w-full" :loading="busy" :disabled="!file || !passphrase"><ArchiveRestore /> {{ t('reliability.restoreRun') }}</Button>
    <Button type="button" variant="subtle" class="w-full" :disabled="busy" @click="emit('back')"><ArrowLeft /> {{ t('reliability.restoreBack') }}</Button>
  </form>
</template>
