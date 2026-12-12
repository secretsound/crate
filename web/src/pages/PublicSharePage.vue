<script setup lang="ts">
import { useQuery } from '@tanstack/vue-query'
import { ArrowLeft, Download, FileText, Lock, Moon, Sun } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import * as api from '@/api'
import { ApiError, type PublicShare, type PublicShareDoc } from '@/api'
import Logo from '@/components/brand/Logo.vue'
import ImageViewer from '@/components/documents/ImageViewer.vue'
import PdfViewer from '@/components/documents/PdfViewer.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { formatDate, isImage } from '@/lib/format'
import { errorMessage } from '@/lib/notify'
import { usePreferences } from '@/stores/preferences'

/** Public, login-free viewer for /s/<token> share links. */
const { t, locale } = useI18n()
const route = useRoute()
const prefs = usePreferences()
const token = computed(() => String(route.params.token || ''))

const info = useQuery({
  queryKey: computed(() => ['public-share', token.value]),
  queryFn: () => api.shares.publicInfo(token.value),
  retry: false,
  staleTime: Infinity,
})
const unavailable = computed(() => info.isError.value && !(info.error.value instanceof ApiError && info.error.value.status === 429))
const rateLimited = computed(() => info.error.value instanceof ApiError && info.error.value.status === 429)

const content = ref<PublicShare | null>(null)
const password = ref('')
const busy = ref(false)
const error = ref('')
const selectedId = ref<string | null>(null)
const imageFallback = ref(false)

async function open() {
  busy.value = true
  error.value = ''
  try {
    content.value = await api.shares.publicOpen(token.value, password.value)
    if (content.value.documents?.length === 1) selectedId.value = content.value.documents[0]!.id
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) {
      info.refetch()
      content.value = null
    } else {
      error.value = errorMessage(err)
    }
  } finally {
    busy.value = false
  }
}

// Links without a password open straight away.
watch(
  () => info.data.value,
  (d) => {
    if (d && !d.requiresPassword && !content.value) void open()
  },
  { immediate: true },
)

const docs = computed(() => content.value?.documents ?? [])
const selected = computed<PublicShareDoc | null>(() => docs.value.find((d) => d.id === selectedId.value) ?? null)
const heading = computed(() => content.value?.title || info.data.value?.title || t('access.public.title'))
const previewSrc = computed(() => (selected.value ? api.shares.publicFileUrl(token.value, selected.value.id, 'preview') : ''))
const downloadSrc = (d: PublicShareDoc) => api.shares.publicFileUrl(token.value, d.id, 'download')
watch(selectedId, () => (imageFallback.value = false))
</script>

<template>
  <div class="min-h-dvh bg-background text-foreground" data-testid="public-share">
    <div class="mx-auto flex min-h-dvh w-full flex-col" :class="selected ? 'max-w-none' : 'max-w-3xl px-4 py-8 sm:py-14'">
      <header class="flex items-center justify-between" :class="selected ? 'h-14 shrink-0 border-b border-border px-4' : 'mb-8'">
        <div class="flex min-w-0 items-center gap-3">
          <Button v-if="selected && docs.length > 1" variant="ghost" size="icon" :aria-label="t('document.back')" @click="selectedId = null"><ArrowLeft /></Button>
          <Logo v-if="!selected" size="lg" />
          <h1 v-else class="truncate text-sm font-medium">{{ selected.title }}</h1>
        </div>
        <div class="flex items-center gap-2">
          <Button
            v-if="selected && content?.allowDownload"
            variant="outline"
            size="sm"
            as="a"
            :href="downloadSrc(selected)"
            download
            data-testid="public-download"
          >
            <Download /> {{ t('actions.download') }}
          </Button>
          <Button variant="subtle" size="icon" :aria-label="prefs.isDark ? t('topbar.themeLight') : t('topbar.themeDark')" @click="prefs.toggleTheme()">
            <Sun v-if="prefs.isDark" />
            <Moon v-else />
          </Button>
        </div>
      </header>

      <main class="flex min-h-0 flex-1 flex-col">
        <div v-if="info.isPending.value" class="flex flex-1 items-center justify-center"><Spinner class="size-5" /></div>

        <section v-else-if="unavailable || rateLimited" class="rounded-2xl border border-border bg-card p-8 text-center shadow-xs" data-testid="public-unavailable">
          <h2 class="text-xl font-semibold tracking-tight">{{ rateLimited ? t('access.public.tooMany') : t('access.public.unavailable') }}</h2>
          <p class="mt-2 text-sm text-muted-foreground">{{ rateLimited ? t('access.public.tooManyBody') : t('access.public.unavailableBody') }}</p>
        </section>

        <form
          v-else-if="info.data.value?.requiresPassword && !content"
          class="mx-auto flex w-full max-w-sm flex-col gap-4 rounded-2xl border border-border bg-card p-6 shadow-xs"
          data-testid="public-password"
          @submit.prevent="open"
        >
          <div class="flex flex-col items-center gap-2 text-center">
            <span class="flex size-10 items-center justify-center rounded-full bg-muted"><Lock class="size-4" /></span>
            <h2 class="text-lg font-semibold tracking-tight">{{ heading }}</h2>
            <p class="text-sm text-muted-foreground">{{ t('access.public.passwordBody') }}</p>
          </div>
          <div class="grid gap-1.5">
            <Label for="share-pass">{{ t('access.share.password') }}</Label>
            <Input id="share-pass" v-model="password" type="password" autocomplete="off" required autofocus />
          </div>
          <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
          <Button type="submit" :loading="busy">{{ t('access.public.open') }}</Button>
        </form>

        <div v-else-if="!content" class="flex flex-1 items-center justify-center"><Spinner class="size-5" /></div>

        <template v-else-if="selected">
          <div class="min-h-0 flex-1">
            <PdfViewer v-if="!imageFallback" :key="previewSrc" :src="previewSrc" @error="isImage(selected.mimeType) && (imageFallback = true)" />
            <ImageViewer v-else :src="previewSrc" :alt="selected.title" />
          </div>
        </template>

        <section v-else>
          <h2 class="text-2xl font-semibold tracking-tight">{{ heading }}</h2>
          <p v-if="content.expiresAt" class="mt-1 text-xs text-muted-foreground">{{ t('access.share.expiresOn', { date: formatDate(content.expiresAt, locale) }) }}</p>
          <ul class="mt-6 overflow-hidden rounded-xl border border-border bg-card">
            <li v-for="d in docs" :key="d.id" class="border-b border-border last:border-0">
              <button type="button" class="flex w-full items-center gap-3 px-4 py-3 text-left text-sm hover:bg-hover" :data-testid="`public-doc-${d.id}`" @click="selectedId = d.id">
                <img
                  :src="api.shares.publicFileUrl(token, d.id, 'thumbnail')"
                  alt=""
                  class="h-12 w-9 shrink-0 rounded-sm border border-border bg-muted object-cover object-top"
                  loading="lazy"
                  @error="($event.target as HTMLImageElement).style.visibility = 'hidden'"
                />
                <span class="min-w-0 flex-1">
                  <span class="block truncate font-medium">{{ d.title }}</span>
                  <span class="text-xs text-muted-foreground">{{ formatDate(d.createdAt, locale) }}<template v-if="d.pageCount"> · {{ t('access.public.pages', { count: d.pageCount }) }}</template></span>
                </span>
                <FileText class="size-4 text-muted-foreground" />
              </button>
            </li>
            <li v-if="!docs.length" class="px-4 py-8 text-center text-sm text-muted-foreground">{{ t('access.public.empty') }}</li>
          </ul>
        </section>
      </main>
    </div>
  </div>
</template>
