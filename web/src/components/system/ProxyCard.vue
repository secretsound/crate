<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { reliability, type SystemConfig } from '@/api'
import Badge from '@/components/ui/Badge.vue'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import Switch from '@/components/ui/Switch.vue'
import Textarea from '@/components/ui/Textarea.vue'
import { notifyError, notifySuccess } from '@/lib/notify'
import { configToWrite, parseProxyList } from '@/lib/reliability'
import { queryClient } from '@/queries'
import { rk } from '@/queries/reliability'
import SystemCard from './SystemCard.vue'

const props = defineProps<{ config: SystemConfig }>()
const { t } = useI18n()

const proxies = ref(props.config.proxy.trustedProxies.join('\n'))
const fa = ref({ ...props.config.proxy.forwardAuth })
const saving = ref(false)

watch(
  () => props.config.proxy,
  (p) => {
    proxies.value = p.trustedProxies.join('\n')
    fa.value = { ...p.forwardAuth }
  },
)

const list = computed(() => parseProxyList(proxies.value))
const dirty = computed(
  () => JSON.stringify(list.value) !== JSON.stringify(props.config.proxy.trustedProxies) || JSON.stringify(fa.value) !== JSON.stringify(props.config.proxy.forwardAuth),
)
const needsProxy = computed(() => fa.value.enabled && !list.value.length)

async function save() {
  saving.value = true
  try {
    await reliability.saveConfig(configToWrite(props.config, { proxy: { trustedProxies: list.value, forwardAuth: { ...fa.value } } }))
    await queryClient.invalidateQueries({ queryKey: rk.config })
    notifySuccess(t('reliability.saved'))
  } catch (err) {
    notifyError(t('reliability.proxySaveFailed'), err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <SystemCard :title="t('reliability.proxyTitle')" :description="t('reliability.proxyBody')">
    <template #actions>
      <Badge :variant="config.detected.trusted ? 'success' : 'neutral'">{{ config.detected.trusted ? t('reliability.proxyBehind') : t('reliability.proxyDirect') }}</Badge>
    </template>

    <div class="space-y-4">
      <div class="space-y-1.5">
        <Label for="trusted-proxies">{{ t('reliability.proxyTrusted') }}</Label>
        <Textarea id="trusted-proxies" v-model="proxies" rows="3" class="font-mono text-xs" spellcheck="false" placeholder="10.0.0.0/8&#10;172.16.0.1" />
        <p class="text-xs text-muted-foreground">{{ t('reliability.proxyTrustedHint') }}</p>
        <p class="text-xs text-muted-foreground tabular" data-testid="proxy-detected">
          {{ t('reliability.proxyDetected', { remote: config.detected.remoteAddr, client: config.detected.client, scheme: config.detected.https ? 'https' : 'http', host: config.detected.host }) }}
        </p>
      </div>

      <div class="space-y-3 rounded-lg border border-border p-3">
        <div class="flex items-center justify-between gap-3">
          <div class="min-w-0">
            <Label for="fa-enabled">{{ t('reliability.forwardAuth') }}</Label>
            <p class="text-xs text-muted-foreground">{{ t('reliability.forwardAuthHint') }}</p>
          </div>
          <Switch id="fa-enabled" v-model="fa.enabled" />
        </div>
        <p v-if="needsProxy" class="text-xs text-warning" role="alert">{{ t('reliability.forwardAuthNeedsProxy') }}</p>
        <div v-if="fa.enabled" class="grid gap-3 sm:grid-cols-3">
          <div class="space-y-1.5">
            <Label for="fa-user">{{ t('reliability.forwardAuthUser') }}</Label>
            <Input id="fa-user" v-model="fa.userHeader" class="font-mono text-xs" spellcheck="false" />
          </div>
          <div class="space-y-1.5">
            <Label for="fa-email">{{ t('reliability.forwardAuthEmail') }}</Label>
            <Input id="fa-email" v-model="fa.emailHeader" class="font-mono text-xs" spellcheck="false" />
          </div>
          <div class="space-y-1.5">
            <Label for="fa-groups">{{ t('reliability.forwardAuthGroups') }}</Label>
            <Input id="fa-groups" v-model="fa.groupsHeader" class="font-mono text-xs" spellcheck="false" />
          </div>
          <div class="flex items-center justify-between gap-3 sm:col-span-3">
            <div class="min-w-0">
              <Label for="fa-provision">{{ t('reliability.forwardAuthProvision') }}</Label>
              <p class="text-xs text-muted-foreground">{{ t('reliability.forwardAuthProvisionHint') }}</p>
            </div>
            <Switch id="fa-provision" v-model="fa.autoProvision" />
          </div>
          <div v-if="fa.autoProvision" class="space-y-1.5 sm:col-span-2">
            <Label for="fa-admin">{{ t('reliability.forwardAuthAdminGroup') }}</Label>
            <Input id="fa-admin" v-model="fa.adminGroup" :placeholder="t('common.optional')" />
            <p class="text-xs text-muted-foreground">{{ t('reliability.forwardAuthAdminGroupHint') }}</p>
          </div>
        </div>
      </div>

      <p v-if="config.acmeDomain" class="text-xs text-muted-foreground">{{ t('reliability.acmeOn', { domain: config.acmeDomain }) }}</p>
      <p v-else class="text-xs text-muted-foreground">{{ t('reliability.acmeOff') }}</p>

      <div class="flex justify-end">
        <Button size="sm" :disabled="!dirty" :loading="saving" @click="save">{{ t('common.save') }}</Button>
      </div>
    </div>
  </SystemCard>
</template>
