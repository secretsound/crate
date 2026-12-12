<script setup lang="ts">
import { AlertTriangle, PlugZap } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type BackupConfig, type BackupConfigWrite } from '@/api'
import Button from '@/components/ui/Button.vue'
import Checkbox from '@/components/ui/Checkbox.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import Switch from '@/components/ui/Switch.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { looksLikeCron, scheduleKind } from '@/lib/reliability'
import { queryClient } from '@/queries'
import { rk, useBackupConfig, useBackupRemotes } from '@/queries/reliability'
import ScheduleField from './ScheduleField.vue'
import SystemCard from './SystemCard.vue'

const { t } = useI18n()
const cfgQuery = useBackupConfig()
const remotes = useBackupRemotes()

const form = ref<BackupConfigWrite | null>(null)
const baseline = ref('')
const passphrase = ref('')
const passphrase2 = ref('')
const s3Secret = ref('')
const sftpPassword = ref('')
const sftpKey = ref('')
const saving = ref(false)
const testing = ref(false)
const testResult = ref<{ ok: boolean; error?: string } | null>(null)

function fromServer(c: BackupConfig): BackupConfigWrite {
  return {
    enabled: c.enabled,
    schedule: c.schedule,
    keep: c.keep,
    compression: c.compression,
    includes: { ...c.includes },
    target: { ...c.target },
  }
}

watch(
  () => cfgQuery.data.value,
  (c) => {
    if (!c) return
    const f = fromServer(c)
    form.value = f
    baseline.value = JSON.stringify(f)
  },
  { immediate: true },
)

const cfg = computed(() => cfgQuery.data.value)
const secretsDirty = computed(() => !!(passphrase.value || s3Secret.value || sftpPassword.value || sftpKey.value))
const dirty = computed(() => !!form.value && (JSON.stringify(form.value) !== baseline.value || secretsDirty.value))
const mismatch = computed(() => !!passphrase.value && passphrase.value !== passphrase2.value)
const needsPassphrase = computed(() => !!form.value?.enabled && !cfg.value?.hasPassphrase && !passphrase.value)
const scheduleOk = computed(() => !!form.value && (scheduleKind(form.value.schedule) !== 'custom' || looksLikeCron(form.value.schedule)))
const canSave = computed(() => dirty.value && !mismatch.value && !needsPassphrase.value && scheduleOk.value && (form.value?.keep ?? 0) >= 1)

const kinds = ['local', 's3', 'sftp', 'remote'] as const

async function save() {
  if (!form.value) return
  saving.value = true
  try {
    const body: BackupConfigWrite = { ...form.value }
    if (passphrase.value) body.passphrase = passphrase.value
    if (s3Secret.value) body.s3Secret = s3Secret.value
    if (sftpPassword.value) body.sftpPassword = sftpPassword.value
    if (sftpKey.value) body.sftpKey = sftpKey.value
    const next = await reliability.backups.saveConfig(body)
    queryClient.setQueryData(rk.backupConfig, next)
    passphrase.value = passphrase2.value = s3Secret.value = sftpPassword.value = sftpKey.value = ''
    testResult.value = null
    await Promise.all([queryClient.invalidateQueries({ queryKey: rk.backups }), queryClient.invalidateQueries({ queryKey: rk.health })])
    notifySuccess(t('reliability.saved'))
  } catch (err) {
    notifyError(t('reliability.backupSaveFailed'), err)
  } finally {
    saving.value = false
  }
}

async function test() {
  testing.value = true
  testResult.value = null
  try {
    testResult.value = await reliability.backups.testTarget()
  } catch (err) {
    testResult.value = { ok: false, error: err instanceof Error ? err.message : String(err) }
  } finally {
    testing.value = false
  }
}
</script>

<template>
  <SystemCard :title="t('reliability.backupTitle')" :description="t('reliability.backupBody')">
    <div v-if="!form" class="space-y-3"><Skeleton class="h-9" /><Skeleton class="h-9" /><Skeleton class="h-24" /></div>
    <form v-else class="space-y-5" @submit.prevent="save">
      <div class="flex items-center justify-between gap-3">
        <Label for="backup-enabled">{{ t('reliability.backupEnable') }}</Label>
        <Switch id="backup-enabled" v-model="form.enabled" />
      </div>

      <div class="flex flex-wrap items-end gap-x-6 gap-y-3">
        <ScheduleField v-model="form.schedule" />
        <div class="space-y-2">
          <Label for="backup-keep">{{ t('reliability.backupKeep') }}</Label>
          <Input id="backup-keep" v-model.number="form.keep" type="number" min="1" max="365" class="w-24" />
        </div>
        <div class="space-y-2">
          <Label for="backup-compression">{{ t('reliability.backupCompression') }}</Label>
          <select id="backup-compression" v-model="form.compression" class="h-9 rounded-lg border border-input bg-background px-2 text-sm">
            <option value="zstd">zstd</option>
            <option value="gzip">gzip</option>
          </select>
        </div>
      </div>

      <fieldset class="space-y-2">
        <legend class="text-sm font-medium">{{ t('reliability.backupIncludes') }}</legend>
        <p class="text-xs text-muted-foreground">{{ t('reliability.backupIncludesHint') }}</p>
        <div class="flex flex-wrap gap-x-6 gap-y-2">
          <label class="flex items-center gap-2 text-sm"><Checkbox v-model="form.includes.originals" /> {{ t('reliability.includeOriginals') }}</label>
          <label class="flex items-center gap-2 text-sm"><Checkbox v-model="form.includes.archives" /> {{ t('reliability.includeArchives') }}</label>
          <label class="flex items-center gap-2 text-sm"><Checkbox v-model="form.includes.thumbnails" /> {{ t('reliability.includeThumbnails') }}</label>
        </div>
      </fieldset>

      <fieldset class="space-y-3">
        <legend class="text-sm font-medium">{{ t('reliability.backupTarget') }}</legend>
        <div class="flex flex-wrap gap-2" role="radiogroup" :aria-label="t('reliability.backupTarget')">
          <label
            v-for="k in kinds"
            :key="k"
            class="cursor-pointer rounded-lg border px-3 py-1.5 text-sm has-[:checked]:border-primary has-[:checked]:bg-primary-soft has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-ring"
            :class="form.target.kind === k ? 'border-primary' : 'border-border'"
          >
            <input v-model="form.target.kind" type="radio" name="backup-target" :value="k" class="sr-only" />
            {{ t(`reliability.target_${k}`) }}
          </label>
        </div>

        <div v-if="form.target.kind === 'local'" class="space-y-1.5">
          <Label for="t-dir">{{ t('reliability.targetDir') }}</Label>
          <Input id="t-dir" v-model="form.target.dir" class="font-mono text-xs" spellcheck="false" placeholder="/data/backups" />
          <p class="text-xs text-muted-foreground">{{ t('reliability.targetLocalHint') }}</p>
        </div>

        <div v-else-if="form.target.kind === 's3'" class="grid gap-3 sm:grid-cols-2">
          <div class="space-y-1.5">
            <Label for="s3-endpoint">{{ t('reliability.s3Endpoint') }}</Label>
            <Input id="s3-endpoint" v-model="form.target.endpoint" placeholder="https://s3.example.com" spellcheck="false" />
          </div>
          <div class="space-y-1.5">
            <Label for="s3-region">{{ t('reliability.s3Region') }}</Label>
            <Input id="s3-region" v-model="form.target.region" placeholder="us-east-1" />
          </div>
          <div class="space-y-1.5">
            <Label for="s3-bucket">{{ t('reliability.s3Bucket') }}</Label>
            <Input id="s3-bucket" v-model="form.target.bucket" />
          </div>
          <div class="space-y-1.5">
            <Label for="s3-dir">{{ t('reliability.targetPrefix') }}</Label>
            <Input id="s3-dir" v-model="form.target.dir" placeholder="crate" />
          </div>
          <div class="space-y-1.5">
            <Label for="s3-key">{{ t('reliability.s3AccessKey') }}</Label>
            <Input id="s3-key" v-model="form.target.accessKey" autocomplete="off" spellcheck="false" />
          </div>
          <div class="space-y-1.5">
            <Label for="s3-secret">{{ t('reliability.s3Secret') }}</Label>
            <Input id="s3-secret" v-model="s3Secret" type="password" autocomplete="new-password" :placeholder="cfg?.hasSecretKey ? t('reliability.secretSet') : ''" />
          </div>
        </div>

        <div v-else-if="form.target.kind === 'sftp'" class="grid gap-3 sm:grid-cols-2">
          <div class="space-y-1.5">
            <Label for="sftp-host">{{ t('reliability.sftpHost') }}</Label>
            <Input id="sftp-host" v-model="form.target.host" spellcheck="false" />
          </div>
          <div class="space-y-1.5">
            <Label for="sftp-port">{{ t('reliability.sftpPort') }}</Label>
            <Input id="sftp-port" v-model.number="form.target.port" type="number" min="1" max="65535" placeholder="22" />
          </div>
          <div class="space-y-1.5">
            <Label for="sftp-user">{{ t('reliability.sftpUser') }}</Label>
            <Input id="sftp-user" v-model="form.target.user" autocomplete="off" spellcheck="false" />
          </div>
          <div class="space-y-1.5">
            <Label for="sftp-dir">{{ t('reliability.targetDir') }}</Label>
            <Input id="sftp-dir" v-model="form.target.dir" class="font-mono text-xs" placeholder="/backups/crate" />
          </div>
          <div class="space-y-1.5">
            <Label for="sftp-pass">{{ t('reliability.sftpPassword') }}</Label>
            <Input id="sftp-pass" v-model="sftpPassword" type="password" autocomplete="new-password" :placeholder="cfg?.hasPassword ? t('reliability.secretSet') : ''" />
          </div>
          <div class="space-y-1.5">
            <Label for="sftp-key">{{ t('reliability.sftpKey') }}</Label>
            <Input id="sftp-key" v-model="sftpKey" type="password" autocomplete="off" :placeholder="cfg?.hasKey ? t('reliability.secretSet') : t('reliability.sftpKeyHint')" />
          </div>
        </div>

        <div v-else class="grid gap-3 sm:grid-cols-2">
          <div class="space-y-1.5">
            <Label for="remote-id">{{ t('reliability.remote') }}</Label>
            <select id="remote-id" v-model="form.target.remoteId" class="h-9 w-full rounded-lg border border-input bg-background px-2 text-sm">
              <option value="" disabled>{{ t('reliability.remoteChoose') }}</option>
              <option v-for="r in remotes.data.value ?? []" :key="r.id" :value="r.id">{{ r.name }} ({{ r.provider }})</option>
            </select>
            <p v-if="remotes.data.value && !remotes.data.value.length" class="text-xs text-warning">{{ t('reliability.remoteNone') }}</p>
          </div>
          <div class="space-y-1.5">
            <Label for="remote-dir">{{ t('reliability.targetPrefix') }}</Label>
            <Input id="remote-dir" v-model="form.target.dir" placeholder="crate-backups" />
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <Button type="button" size="sm" variant="outline" :loading="testing" :disabled="dirty" @click="test"><PlugZap /> {{ t('reliability.testTarget') }}</Button>
          <span v-if="dirty" class="text-xs text-muted-foreground">{{ t('reliability.testSaveFirst') }}</span>
          <span v-else-if="testResult" role="status" class="text-sm" :class="testResult.ok ? 'text-success' : 'text-destructive'">
            {{ testResult.ok ? t('reliability.testOk') : testResult.error }}
          </span>
        </div>
      </fieldset>

      <fieldset class="space-y-3 rounded-lg border border-border p-3">
        <legend class="px-1 text-sm font-medium">{{ t('reliability.passphraseTitle') }}</legend>
        <div class="flex items-start gap-2 rounded-md bg-warning-soft p-2.5 text-xs text-warning" role="note">
          <AlertTriangle class="mt-0.5 size-3.5 shrink-0" />
          <span>{{ t('reliability.passphraseWarning') }}</span>
        </div>
        <div class="grid gap-3 sm:grid-cols-2">
          <div class="space-y-1.5">
            <Label for="bk-pass">{{ cfg?.hasPassphrase ? t('reliability.passphraseChange') : t('reliability.passphrase') }}</Label>
            <Input id="bk-pass" v-model="passphrase" type="password" autocomplete="new-password" :placeholder="cfg?.hasPassphrase ? t('reliability.secretSet') : ''" />
          </div>
          <div class="space-y-1.5">
            <Label for="bk-pass2">{{ t('reliability.passphraseConfirm') }}</Label>
            <Input id="bk-pass2" v-model="passphrase2" type="password" autocomplete="new-password" :invalid="mismatch" />
          </div>
        </div>
        <p v-if="mismatch" class="text-xs text-destructive" role="alert">{{ t('reliability.passphraseMismatch') }}</p>
        <p v-else-if="needsPassphrase" class="text-xs text-destructive" role="alert">{{ t('reliability.passphraseRequired') }}</p>
        <p class="text-xs text-muted-foreground">{{ t('reliability.passphraseStored') }}</p>
      </fieldset>

      <div class="flex justify-end"><Button type="submit" :disabled="!canSave" :loading="saving">{{ t('common.save') }}</Button></div>
    </form>
  </SystemCard>
</template>
