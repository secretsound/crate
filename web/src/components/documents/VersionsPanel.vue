<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import type { ID } from '@/api'
import Button from '@/components/ui/Button.vue'
import { notify, notifyError } from '@/lib/notify'
import { formatDateTime } from '@/lib/format'
import { invalidateDocumentData } from '@/queries/cache'
import { queryClient, useVersions } from '@/queries'
import { qk } from '@/queries/keys'

const props = defineProps<{ docId: ID }>()
const { t, locale } = useI18n()
const versions = useVersions(() => props.docId)

async function restore(version: number) {
  try {
    await api.documents.restoreVersion(props.docId, version)
    notify(t('versions.restored'))
    await queryClient.invalidateQueries({ queryKey: qk.versions(props.docId) })
    await queryClient.invalidateQueries({ queryKey: qk.pages(props.docId) })
    await invalidateDocumentData(queryClient)
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}
</script>

<template>
  <section class="flex flex-col gap-2">
    <h2 class="text-xs font-medium text-muted-foreground">{{ t('versions.title') }}</h2>
    <p v-if="!versions.data.value?.length" class="text-[13px] text-subtle-foreground">{{ t('versions.empty') }}</p>
    <ul v-else class="flex flex-col gap-1.5">
      <li v-for="v in versions.data.value" :key="v.id" class="flex items-center gap-2 text-[13px]">
        <div class="min-w-0 flex-1">
          <div class="truncate">
            {{ t('versions.number', { n: v.version }) }}
            <span v-if="v.current" class="text-muted-foreground">· {{ t('versions.current') }}</span>
          </div>
          <div class="truncate text-[11px] text-subtle-foreground">{{ v.reason }} · {{ formatDateTime(v.createdAt, locale) }}</div>
        </div>
        <a class="text-muted-foreground hover:text-foreground" :href="api.documents.versionDownloadUrl(docId, v.version)">{{ t('versions.download') }}</a>
        <Button v-if="!v.current" variant="ghost" size="sm" @click="restore(v.version)">{{ t('versions.restore') }}</Button>
      </li>
    </ul>
  </section>
</template>
