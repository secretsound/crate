<script setup lang="ts">
import { SearchX } from '@lucide/vue'
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import * as api from '@/api'
import { ApiError } from '@/api'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { errorMessage } from '@/lib/notify'

/** Opened by scanning an ASN label: jumps to the document or says it isn't filed yet. */
const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const state = ref<'loading' | 'missing' | 'error'>('loading')
const message = ref('')
const asn = ref(0)

async function resolve() {
  const n = Number(route.params.n)
  asn.value = n
  state.value = 'loading'
  if (!Number.isInteger(n) || n < 1) {
    state.value = 'missing'
    return
  }
  try {
    const hit = await api.asn.resolve(n)
    await router.replace({ name: 'document', params: { id: hit.id } })
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) state.value = 'missing'
    else {
      state.value = 'error'
      message.value = errorMessage(err)
    }
  }
}

onMounted(resolve)
watch(() => route.params.n, resolve)
</script>

<template>
  <div class="mx-auto w-full max-w-xl px-4 py-12">
    <div v-if="state === 'loading'" class="flex items-center justify-center gap-2 py-16 text-sm text-muted-foreground" role="status">
      <Spinner /> {{ t('capture.asn.looking', { n: asn }) }}
    </div>
    <EmptyState
      v-else-if="state === 'missing'"
      :icon="SearchX"
      :title="t('capture.asn.missingTitle', { n: asn })"
      :description="t('capture.asn.missingBody')"
      data-testid="asn-missing"
    >
      <Button variant="outline" @click="router.push('/documents')">{{ t('capture.asn.browse') }}</Button>
      <Button @click="router.push('/inbox')">{{ t('capture.asn.inbox') }}</Button>
    </EmptyState>
    <EmptyState v-else :icon="SearchX" :title="t('capture.asn.errorTitle')" :description="message">
      <Button @click="resolve">{{ t('common.retry') }}</Button>
    </EmptyState>
  </div>
</template>
