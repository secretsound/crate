<script setup lang="ts">
import { Plus, Trash2, Upload } from '@lucide/vue'
import { reactive } from 'vue'
import Button from './Button.vue'

const variants = ['primary', 'secondary', 'outline', 'ghost', 'subtle', 'destructive', 'destructive-ghost', 'link'] as const
const state = reactive({ loading: false, disabled: false })
</script>

<template>
  <Story title="Button" group="ui">
    <Variant title="Variants">
      <div class="flex flex-wrap gap-2">
        <Button v-for="v in variants" :key="v" :variant="v" :loading="state.loading" :disabled="state.disabled">{{ v }}</Button>
      </div>
      <template #controls>
        <HstCheckbox v-model="state.loading" title="Loading" />
        <HstCheckbox v-model="state.disabled" title="Disabled" />
      </template>
    </Variant>
    <Variant title="Sizes and icons">
      <div class="flex flex-wrap items-center gap-2">
        <Button size="sm"><Plus /> Small</Button>
        <Button><Upload /> Upload</Button>
        <Button size="lg">Large</Button>
        <Button size="icon" variant="ghost" aria-label="Add"><Plus /></Button>
        <Button size="icon-sm" variant="destructive-ghost" aria-label="Delete"><Trash2 /></Button>
      </div>
    </Variant>
  </Story>
</template>
