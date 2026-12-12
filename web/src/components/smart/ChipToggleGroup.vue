<script setup lang="ts">
/** A labelled set of toggle chips for picking several items; none selected means "all". */
defineProps<{
  label: string
  options: { id: string; name: string }[]
  emptyLabel: string
}>()
const model = defineModel<string[]>({ required: true })

function toggle(id: string) {
  model.value = model.value.includes(id) ? model.value.filter((x) => x !== id) : [...model.value, id]
}
</script>

<template>
  <fieldset class="min-w-0">
    <legend class="mb-1.5 text-[13px] font-medium">{{ label }}</legend>
    <p v-if="!options.length" class="text-sm text-muted-foreground">{{ emptyLabel }}</p>
    <div v-else class="flex flex-wrap gap-1.5">
      <button
        v-for="opt in options"
        :key="opt.id"
        type="button"
        :aria-pressed="model.includes(opt.id)"
        class="max-w-full truncate rounded-full border px-2.5 py-1 text-xs outline-none focus-visible:ring-3 focus-visible:ring-ring/30"
        :class="model.includes(opt.id) ? 'border-primary bg-primary-soft text-foreground' : 'border-border text-muted-foreground hover:bg-accent'"
        @click="toggle(opt.id)"
      >
        {{ opt.name }}
      </button>
    </div>
  </fieldset>
</template>
