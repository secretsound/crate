<script setup lang="ts">
import Logo from './Logo.vue'
</script>

<template>
  <Story title="Logo" group="brand" :layout="{ type: 'grid', width: 220 }">
    <Variant title="Small"><Logo size="sm" /></Variant>
    <Variant title="Medium"><Logo /></Variant>
    <Variant title="Large"><Logo size="lg" /></Variant>
    <Variant title="Mark only"><Logo size="lg" :wordmark="false" /></Variant>
  </Story>
</template>
