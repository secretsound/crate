<script setup lang="ts">
import { Compass } from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import Button from '@/components/ui/Button.vue'
import EmptyState from '@/components/ui/EmptyState.vue'

const { t } = useI18n()
</script>

<template>
  <EmptyState :icon="Compass" :title="t('notFound.title')" :description="t('notFound.body')" class="min-h-[60vh]">
    <Button @click="$router.push('/')">{{ t('notFound.home') }}</Button>
  </EmptyState>
</template>
