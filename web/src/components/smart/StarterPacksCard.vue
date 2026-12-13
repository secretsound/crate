<script setup lang="ts">
import { Sprout } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Button from '@/components/ui/Button.vue'
import StarterPackDialog from './StarterPackDialog.vue'
import StarterSetButton from './StarterSetButton.vue'

const { t } = useI18n()
const open = ref(false)
</script>

<template>
  <section class="rounded-xl border border-border bg-card p-5 shadow-xs" aria-labelledby="starter-packs-title" data-testid="starter-packs-card">
    <div class="flex items-start gap-3">
      <Sprout class="mt-0.5 size-5 shrink-0 text-primary-text" aria-hidden="true" />
      <div class="min-w-0 flex-1">
        <h2 id="starter-packs-title" class="text-[15px] font-semibold tracking-tight">{{ t('smart.packs.cardTitle') }}</h2>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('smart.packs.cardBody') }}</p>
      </div>
      <div class="flex shrink-0 flex-col gap-2">
        <Button variant="outline" size="sm" data-testid="starter-packs-open" @click="open = true">{{ t('smart.packs.choose') }}</Button>
        <StarterSetButton />
      </div>
    </div>
    <StarterPackDialog v-model:open="open" />
  </section>
</template>
