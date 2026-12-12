<script setup lang="ts">
import { DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { ArrowDownUp, Check } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { DocumentSort } from '@/api'
import Button from '@/components/ui/Button.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import { menuItemClass } from '@/components/ui/menu-styles'

const model = defineModel<DocumentSort>({ required: true })
const { t } = useI18n()

const options: { value: DocumentSort; label: string }[] = [
  { value: '-createdAt', label: 'browse.sortNewest' },
  { value: 'createdAt', label: 'browse.sortOldest' },
  { value: '-documentDate', label: 'browse.sortDateNew' },
  { value: 'documentDate', label: 'browse.sortDateOld' },
  { value: 'title', label: 'browse.sortTitleAz' },
  { value: '-title', label: 'browse.sortTitleZa' },
]
const current = computed(() => options.find((o) => o.value === model.value) ?? options[0]!)
</script>

<template>
  <DropdownMenuRoot>
    <DropdownMenuTrigger as-child>
      <Button variant="ghost" size="sm" class="text-muted-foreground" :aria-label="`${t('browse.sort')}: ${t(current.label)}`">
        <ArrowDownUp />
        <span class="max-md:hidden">{{ t(current.label) }}</span>
      </Button>
    </DropdownMenuTrigger>
    <DropdownMenuContent align="end">
      <DropdownMenuRadioGroup v-model="model">
        <DropdownMenuRadioItem v-for="opt in options" :key="opt.value" :value="opt.value" :class="menuItemClass">
          <span class="flex-1">{{ t(opt.label) }}</span>
          <Check v-if="opt.value === model" class="text-primary-text!" />
        </DropdownMenuRadioItem>
      </DropdownMenuRadioGroup>
    </DropdownMenuContent>
  </DropdownMenuRoot>
</template>
