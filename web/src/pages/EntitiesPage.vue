<script setup lang="ts">
import { Boxes } from '@lucide/vue'
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as api from '@/api'
import type { Entity, EntityType } from '@/api'
import Button from '@/components/ui/Button.vue'
import Input from '@/components/ui/Input.vue'
import EmptyState from '@/components/ui/EmptyState.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import { notifyError } from '@/lib/notify'
import { DEFAULT_TAG_COLOR, safeColor } from '@/lib/palette'
import { ENTITY_TYPES, entityIcon } from '@/lib/entities'
import { queryClient, useEntities } from '@/queries'
import { qk } from '@/queries/keys'

const { t } = useI18n()
const router = useRouter()
const entities = useEntities()
const name = ref('')
const type = ref<EntityType>('person')
const relationship = ref('')
const color = ref(DEFAULT_TAG_COLOR)
const typeFilter = ref<EntityType | 'all'>('all')

const shown = computed(() => (entities.data.value ?? []).filter((e) => typeFilter.value === 'all' || e.type === typeFilter.value))
const presentTypes = computed(() => ENTITY_TYPES.filter((ty) => (entities.data.value ?? []).some((e) => e.type === ty)))

async function refresh() {
  await queryClient.invalidateQueries({ queryKey: qk.entities })
}

async function create() {
  const trimmed = name.value.trim()
  if (!trimmed) return
  try {
    await api.entities.create({ name: trimmed, type: type.value, relationship: relationship.value.trim(), color: color.value })
    name.value = ''
    relationship.value = ''
    await refresh()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function setType(entity: Entity, next: EntityType) {
  try {
    await api.entities.update(entity.id, { type: next })
    await refresh()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

async function remove(id: string) {
  try {
    await api.entities.remove(id)
    await refresh()
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
  }
}

const selectClass = 'h-9 rounded-lg border border-input bg-background px-2 text-sm text-foreground'
</script>

<template>
  <div class="mx-auto w-full max-w-3xl px-4 py-6 md:px-8">
    <PageHeader :title="t('entities.title')" :subtitle="t('entities.subtitle')" />
    <form class="mb-6 flex flex-wrap items-end gap-2" data-testid="entity-form" @submit.prevent="create">
      <label class="flex min-w-40 flex-1 flex-col gap-1 text-xs text-muted-foreground">
        {{ t('entities.name') }}
        <Input v-model="name" required />
      </label>
      <label class="flex flex-col gap-1 text-xs text-muted-foreground">
        {{ t('entities.type') }}
        <select v-model="type" :class="selectClass" data-testid="entity-type">
          <option v-for="ty in ENTITY_TYPES" :key="ty" :value="ty">{{ t(`entities.types.${ty}`) }}</option>
        </select>
      </label>
      <label class="flex w-40 flex-col gap-1 text-xs text-muted-foreground">
        {{ t('entities.relationship') }}
        <Input v-model="relationship" :placeholder="t('entities.relationshipHint')" />
      </label>
      <label class="flex flex-col gap-1 text-xs text-muted-foreground">
        {{ t('entities.color') }}
        <input v-model="color" type="color" class="h-9 w-12 rounded-lg border border-input bg-background" />
      </label>
      <Button type="submit">{{ t('entities.new') }}</Button>
    </form>

    <EmptyState
      v-if="entities.isSuccess.value && !entities.data.value?.length"
      :icon="Boxes"
      :title="t('entities.empty')"
      :description="t('entities.emptyBody')"
    />
    <template v-else>
      <div v-if="presentTypes.length > 1" class="mb-3 flex flex-wrap gap-1.5" role="group" :aria-label="t('entities.type')">
        <Button size="sm" :variant="typeFilter === 'all' ? 'secondary' : 'ghost'" @click="typeFilter = 'all'">{{ t('entities.allTypes') }}</Button>
        <Button v-for="ty in presentTypes" :key="ty" size="sm" :variant="typeFilter === ty ? 'secondary' : 'ghost'" @click="typeFilter = ty">
          <component :is="entityIcon(ty)" /> {{ t(`entities.types.${ty}`) }}
        </Button>
      </div>
      <ul class="divide-y divide-border rounded-xl border border-border bg-card">
        <li v-for="entity in shown" :key="entity.id" class="flex items-center gap-3 px-4 py-3">
          <component :is="entityIcon(entity.type)" class="size-4 shrink-0" :style="{ color: safeColor(entity.color) }" />
          <button type="button" class="min-w-0 flex-1 text-left" @click="router.push(`/documents?entity=${entity.id}`)">
            <div class="truncate text-sm font-medium">{{ entity.name }}</div>
            <div class="text-xs text-muted-foreground">
              {{ entity.relationship || t(`entities.types.${entity.type}`) }}
              · {{ t('common.documentsCount', { count: entity.documentCount ?? 0 }, entity.documentCount ?? 0) }}
            </div>
          </button>
          <select
            :value="entity.type"
            :class="selectClass"
            class="h-8 max-sm:hidden"
            :aria-label="t('entities.typeOf', { name: entity.name })"
            @change="setType(entity, ($event.target as HTMLSelectElement).value as EntityType)"
          >
            <option v-for="ty in ENTITY_TYPES" :key="ty" :value="ty">{{ t(`entities.types.${ty}`) }}</option>
          </select>
          <Button variant="ghost" size="sm" @click="remove(entity.id)">{{ t('common.delete') }}</Button>
        </li>
      </ul>
    </template>
  </div>
</template>
