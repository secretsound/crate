<script setup lang="ts">
import { Check, FileText, Moon, Sun, Upload } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import * as api from '@/api'
import { ApiError } from '@/api'
import Logo from '@/components/brand/Logo.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { formatBytes } from '@/lib/format'
import { errorMessage } from '@/lib/notify'
import { usePreferences } from '@/stores/preferences'

const { t, locale } = useI18n()
const route = useRoute()
const prefs = usePreferences()
const token = computed(() => String(route.params.token || ''))
const info = useQuery({
  queryKey: computed(() => ['file-request-public', token.value]),
  queryFn: () => api.sources.requests.public(token.value),
  retry: false,
})

const files = ref<File[]>([])
const password = ref('')
const name = ref('')
const note = ref('')
const dragging = ref(false)
const sending = ref(false)
const sent = ref(0)
const done = ref(false)
const error = ref('')
const input = ref<HTMLInputElement>()

const closed = computed(() => info.data.value?.closed || info.data.value?.expired)
const maxBytes = computed(() => (info.data.value?.maxFileMb || 32) * 1024 * 1024)

function add(list: FileList | File[] | null) {
  if (!list) return
  error.value = ''
  const next = [...files.value]
  for (const file of list) {
    if (file.size > maxBytes.value) {
      error.value = t('sources.public.tooBig', { name: file.name, mb: info.data.value?.maxFileMb || 32 })
      continue
    }
    next.push(file)
  }
  const remaining = info.data.value?.remaining
  files.value = remaining != null ? next.slice(0, remaining) : next
}

function onDrop(ev: DragEvent) {
  dragging.value = false
  add(ev.dataTransfer?.files ?? null)
}

async function send() {
  if (!files.value.length || sending.value) return
  sending.value = true
  error.value = ''
  sent.value = 0
  try {
    for (const file of files.value) {
      const body = new FormData()
      body.append('file', file)
      if (password.value) body.append('password', password.value)
      if (name.value.trim()) body.append('name', name.value.trim())
      if (note.value.trim()) body.append('note', note.value.trim())
      await api.sources.requests.upload(token.value, body)
      sent.value += 1
    }
    done.value = true
    files.value = []
  } catch (err) {
    error.value = err instanceof ApiError ? err.message : errorMessage(err)
  } finally {
    sending.value = false
  }
}
</script>

<template>
  <div class="min-h-dvh bg-background text-foreground">
    <div class="mx-auto flex min-h-dvh w-full max-w-lg flex-col px-4 py-8 sm:py-14">
      <header class="mb-8 flex items-center justify-between">
        <Logo size="lg" />
        <Button variant="subtle" size="icon" :aria-label="prefs.isDark ? t('topbar.themeLight') : t('topbar.themeDark')" @click="prefs.toggleTheme()">
          <Sun v-if="prefs.isDark" />
          <Moon v-else />
        </Button>
      </header>

      <main class="flex flex-1 flex-col">
        <p v-if="info.isPending.value" class="text-sm text-muted-foreground">{{ t('common.loading') }}</p>
        <section v-else-if="info.isError.value || closed" class="rounded-2xl border border-border bg-card p-8 text-center shadow-xs">
          <h1 class="text-xl font-semibold tracking-tight">{{ info.data.value?.expired ? t('sources.public.expired') : t('sources.public.closed') }}</h1>
          <p class="mt-2 text-sm text-muted-foreground">{{ t('sources.public.closedBody') }}</p>
        </section>
        <section v-else-if="done" class="rounded-2xl border border-border bg-card p-8 text-center shadow-xs">
          <div class="mx-auto mb-4 flex size-12 items-center justify-center rounded-full bg-success text-white">
            <Check class="size-5" />
          </div>
          <h1 class="text-xl font-semibold tracking-tight">{{ t('sources.public.success') }}</h1>
          <p class="mt-2 text-sm text-muted-foreground">{{ t('sources.public.successBody') }}</p>
          <Button class="mt-6" variant="outline" @click="done = false">{{ t('sources.public.another') }}</Button>
        </section>
        <form v-else class="flex flex-col gap-5" @submit.prevent="send">
          <div>
            <h1 class="text-2xl font-semibold tracking-tight">{{ info.data.value?.title || t('sources.public.title') }}</h1>
            <p v-if="info.data.value?.message" class="mt-2 text-sm text-muted-foreground">{{ info.data.value.message }}</p>
            <p v-if="info.data.value?.remaining != null" class="mt-2 text-xs text-muted-foreground">
              {{ t('sources.public.remaining', { count: info.data.value.remaining }, info.data.value.remaining) }}
            </p>
          </div>

          <button
            type="button"
            class="flex flex-col items-center justify-center rounded-2xl border border-dashed px-6 py-12 text-center transition-colors"
            :class="dragging ? 'border-primary bg-primary-soft' : 'border-border-strong bg-card hover:bg-hover'"
            @click="input?.click()"
            @dragover.prevent="dragging = true"
            @dragleave="dragging = false"
            @drop.prevent="onDrop"
          >
            <Upload class="mb-3 size-5 text-muted-foreground" />
            <span class="text-sm font-medium">{{ t('sources.public.drop') }}</span>
            <span class="mt-1 text-xs text-muted-foreground">{{ t('sources.public.dropHint') }}</span>
          </button>
          <input ref="input" type="file" multiple class="sr-only" @change="add(($event.target as HTMLInputElement).files)" />

          <ul v-if="files.length" class="overflow-hidden rounded-xl border border-border bg-card">
            <li v-for="(file, i) in files" :key="file.name + i" class="flex items-center gap-3 border-b border-border px-4 py-2.5 text-sm last:border-0">
              <FileText class="size-4 shrink-0 text-muted-foreground" />
              <span class="min-w-0 flex-1 truncate">{{ file.name }}</span>
              <span class="text-xs text-muted-foreground tabular">{{ formatBytes(file.size, locale) }}</span>
            </li>
          </ul>

          <div v-if="info.data.value?.requiresPassword" class="flex flex-col gap-1.5">
            <Label for="up-pass">{{ t('sources.public.password') }}</Label>
            <Input id="up-pass" v-model="password" type="password" required autocomplete="off" />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="up-name">{{ t('sources.public.yourName') }}</Label>
            <Input id="up-name" v-model="name" maxlength="200" autocomplete="name" />
          </div>
          <div class="flex flex-col gap-1.5">
            <Label for="up-note">{{ t('sources.public.note') }}</Label>
            <Textarea id="up-note" v-model="note" rows="3" />
          </div>
          <p v-if="error" class="text-sm text-destructive">{{ error }}</p>
          <Button type="submit" size="lg" :loading="sending" :disabled="!files.length">
            {{ sending ? t('sources.public.sending', { done: sent, total: files.length }) : files.length ? t('sources.public.send', { count: files.length }, files.length) : t('sources.public.sendIdle') }}
          </Button>
        </form>
      </main>
    </div>
  </div>
</template>
