<script setup lang="ts">
import { CheckCircle2, ListTodo, XCircle } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import Button from '@/components/ui/Button.vue'
import Skeleton from '@/components/ui/Skeleton.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import IntegrityCard from '@/components/system/IntegrityCard.vue'
import MetricsCard from '@/components/system/MetricsCard.vue'
import ProxyCard from '@/components/system/ProxyCard.vue'
import ResourceStats from '@/components/system/ResourceStats.vue'
import UpdateCard from '@/components/system/UpdateCard.vue'
import { useSystemStatus } from '@/queries'
import { useSystemConfig } from '@/queries/reliability'

const { t } = useI18n()
const system = useSystemStatus()
const config = useSystemConfig()
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8 md:py-8">
    <PageHeader :title="t('admin.systemTitle')" :subtitle="t('admin.systemSubtitle')">
      <Button variant="outline" size="sm" @click="$router.push({ name: 'jobs' })"><ListTodo /> {{ t('nav.jobs') }}</Button>
    </PageHeader>

    <section class="rounded-xl border border-border bg-card px-5 py-2 shadow-xs" :aria-label="t('settings.system')">
      <dl class="divide-y divide-border text-sm">
        <template v-if="system.data.value">
          <div class="flex items-center justify-between py-2.5">
            <dt class="text-muted-foreground">{{ t('settings.version') }}</dt>
            <dd class="font-mono text-[13px]">{{ system.data.value.version }}</dd>
          </div>
          <div class="flex items-center justify-between py-2.5">
            <dt class="text-muted-foreground">{{ t('settings.database') }}</dt>
            <dd>{{ system.data.value.database }}</dd>
          </div>
          <div class="flex items-center justify-between py-2.5">
            <dt class="text-muted-foreground">{{ t('settings.ocr') }}</dt>
            <dd class="flex items-center gap-1.5">
              <CheckCircle2 v-if="system.data.value.ocrAvailable" class="size-4 text-success" />
              <XCircle v-else class="size-4 text-destructive" />
              {{ system.data.value.ocrAvailable ? t('settings.available') : t('settings.unavailable') }}
            </dd>
          </div>
          <div class="flex items-center justify-between py-2.5">
            <dt class="text-muted-foreground">{{ t('settings.thumbnails') }}</dt>
            <dd class="flex items-center gap-1.5">
              <CheckCircle2 v-if="system.data.value.thumbnailerAvailable" class="size-4 text-success" />
              <XCircle v-else class="size-4 text-destructive" />
              {{ system.data.value.thumbnailerAvailable ? t('settings.available') : t('settings.unavailable') }}
            </dd>
          </div>
          <div class="flex items-center justify-between gap-4 py-2.5">
            <dt class="text-muted-foreground">{{ t('settings.queue') }}</dt>
            <dd class="text-right tabular">{{ t('settings.queueDetail', system.data.value.queue) }}</dd>
          </div>
          <div class="flex items-center justify-between py-2.5">
            <dt class="text-muted-foreground">{{ t('settings.lowResource') }}</dt>
            <dd>{{ system.data.value.lowResource ? t('settings.on') : t('settings.off') }}</dd>
          </div>
        </template>
        <template v-else>
          <div v-for="i in 5" :key="i" class="flex justify-between py-3"><Skeleton class="h-4 w-32" /><Skeleton class="h-4 w-24" /></div>
        </template>
      </dl>
    </section>

    <div class="mt-6 flex flex-col gap-6">
      <ResourceStats />
      <template v-if="config.data.value">
        <IntegrityCard :config="config.data.value" />
        <UpdateCard :config="config.data.value" />
        <ProxyCard :config="config.data.value" />
        <MetricsCard :config="config.data.value" />
      </template>
      <template v-else-if="config.isPending.value">
        <Skeleton class="h-48 rounded-xl" />
        <Skeleton class="h-48 rounded-xl" />
      </template>
    </div>
  </div>
</template>
