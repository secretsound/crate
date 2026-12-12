<script setup lang="ts">
import { computed, useId } from 'vue'
import type { HTMLAttributes } from 'vue'
import Input from '@/components/ui/Input.vue'
import { useLocations } from '@/queries/capture'

/** Text input with the managed list of physical locations as suggestions. */
defineProps<{ id?: string; placeholder?: string; class?: HTMLAttributes['class']; ariaLabel?: string }>()
const model = defineModel<string>({ default: '' })
const emit = defineEmits<{ commit: [value: string] }>()
const listId = useId()
const locations = useLocations()
const names = computed(() => (locations.data.value ?? []).map((l) => l.name))
</script>

<template>
  <div class="min-w-0">
    <Input
      :id="id"
      v-model="model"
      :list="listId"
      :placeholder="placeholder"
      :aria-label="ariaLabel"
      :class="$props.class"
      maxlength="120"
      autocomplete="off"
      @change="emit('commit', model.trim())"
      @keydown.enter="($event.target as HTMLInputElement).blur()"
    />
    <datalist :id="listId">
      <option v-for="n in names" :key="n" :value="n" />
    </datalist>
  </div>
</template>
