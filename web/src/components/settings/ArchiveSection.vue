<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import type { ConfigDocument } from '@/api'
import Button from '@/components/ui/Button.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { notify, notifyError } from '@/lib/notify'

const { t } = useI18n()
const passwords = useQuery({ queryKey: ['pdf-passwords'], queryFn: api.system.pdfPasswords })
const text = ref('')
watch(
  passwords.data,
  (data) => {
    text.value = (data?.passwords ?? []).join('\n')
  },
  { immediate: true },
)

async function savePasswords() {
  try {
    const list = text.value.split('\n').map((line) => line.trim()).filter(Boolean)
    await api.system.setPdfPasswords(list)
    notify(t('settings.pdfPasswordsSaved'))
    await passwords.refetch()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function download() {
  try {
    const doc = await api.system.exportConfig()
    const blob = new Blob([JSON.stringify(doc, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'crate-config.json'
    a.click()
    URL.revokeObjectURL(url)
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function onFile(e: Event) {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (!file) return
  try {
    const doc = JSON.parse(await file.text()) as ConfigDocument
    const res = await api.system.importConfig(doc)
    const created = Object.values(res.results).reduce((n, r) => n + r.created, 0)
    notify(t('settings.imported', { count: created }))
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="s-archive">
    <h2 id="s-archive" class="text-[15px] font-semibold tracking-tight">{{ t('settings.archive') }}</h2>
    <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.pdfPasswordsBody') }}</p>
    <Textarea v-model="text" rows="4" class="mt-3 font-mono text-xs" :placeholder="t('settings.pdfPasswordsHint')" />
    <Button class="mt-3" size="sm" @click="savePasswords">{{ t('settings.pdfPasswordsSave') }}</Button>

    <h3 class="mt-6 text-sm font-medium">{{ t('settings.registry') }}</h3>
    <p class="mt-0.5 text-sm text-muted-foreground">{{ t('settings.exportBody') }}</p>
    <div class="mt-3 flex flex-wrap gap-2">
      <Button variant="outline" size="sm" @click="download">{{ t('settings.exportButton') }}</Button>
      <label class="inline-flex">
        <input type="file" accept="application/json" class="sr-only" @change="onFile" />
        <span class="inline-flex h-8 cursor-pointer items-center rounded-lg border border-border px-3 text-sm hover:bg-hover">{{ t('settings.importButton') }}</span>
      </label>
    </div>
  </section>
</template>
