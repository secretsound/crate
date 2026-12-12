<script setup lang="ts">
import { Check, ListChecks } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { checklists, type Checklist } from '@/api/smart'
import Button from '@/components/ui/Button.vue'
import Dialog from '@/components/ui/Dialog.vue'
import Input from '@/components/ui/Input.vue'
import Label from '@/components/ui/Label.vue'
import { notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { useEntities } from '@/queries'
import { sk, useChecklistTemplates } from '@/queries/smart'

const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ created: [checklist: Checklist] }>()
const { t, locale } = useI18n()
const templates = useChecklistTemplates(() => locale.value)
const entities = useEntities()

/** '' is a blank checklist. */
const templateId = ref<string>('')
const name = ref('')
const entityId = ref('')
const dueDate = ref('')
const saving = ref(false)

const picked = computed(() => templates.data.value?.find((x) => x.id === templateId.value))

watch(open, (v) => {
  if (!v) return
  templateId.value = templates.data.value?.[0]?.id ?? ''
  name.value = ''
  entityId.value = ''
  dueDate.value = ''
})

async function create() {
  saving.value = true
  try {
    const c = await checklists.create({
      templateId: templateId.value || undefined,
      lang: locale.value,
      name: name.value.trim() || undefined,
      entityId: entityId.value || null,
      dueDate: dueDate.value || null,
    })
    await queryClient.invalidateQueries({ queryKey: sk.checklists })
    open.value = false
    emit('created', c)
  } catch (err) {
    notifyError(t('smart.checklists.createFailed'), err)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Dialog v-model:open="open" :title="t('smart.checklists.newTitle')" :description="t('smart.checklists.newBody')" size="lg">
    <div class="flex flex-col gap-4">
      <div role="radiogroup" :aria-label="t('smart.checklists.template')" class="grid gap-2 sm:grid-cols-2">
        <button
          v-for="tpl in templates.data.value ?? []"
          :key="tpl.id"
          type="button"
          role="radio"
          :aria-checked="templateId === tpl.id"
          class="flex items-start gap-2 rounded-lg border p-3 text-left transition-colors hover:bg-hover"
          :class="templateId === tpl.id ? 'border-primary bg-primary-soft' : 'border-border'"
          @click="templateId = tpl.id"
        >
          <ListChecks class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <span class="min-w-0 flex-1">
            <span class="block text-sm font-medium">{{ tpl.name }}</span>
            <span class="block text-xs text-muted-foreground">{{ t('smart.checklists.stepCount', { count: tpl.items.length }, tpl.items.length) }}</span>
          </span>
          <Check v-if="templateId === tpl.id" class="size-4 text-primary-text" />
        </button>
        <button
          type="button"
          role="radio"
          :aria-checked="templateId === ''"
          class="flex items-start gap-2 rounded-lg border p-3 text-left transition-colors hover:bg-hover"
          :class="templateId === '' ? 'border-primary bg-primary-soft' : 'border-border'"
          @click="templateId = ''"
        >
          <ListChecks class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
          <span class="min-w-0 flex-1">
            <span class="block text-sm font-medium">{{ t('smart.checklists.blank') }}</span>
            <span class="block text-xs text-muted-foreground">{{ t('smart.checklists.blankBody') }}</span>
          </span>
        </button>
      </div>
      <p v-if="picked" class="text-sm text-muted-foreground">{{ picked.description }}</p>

      <div class="flex flex-col gap-1.5">
        <Label for="cl-name">{{ t('smart.checklists.name') }}</Label>
        <Input id="cl-name" v-model="name" :placeholder="picked?.name ?? t('smart.checklists.namePlaceholder')" maxlength="200" />
      </div>
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="flex flex-col gap-1.5">
          <Label for="cl-entity">{{ t('smart.checklists.entity') }}</Label>
          <select
            id="cl-entity"
            v-model="entityId"
            class="h-9 rounded-lg border border-input bg-background px-3 text-sm shadow-xs focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/20 focus-visible:outline-none"
          >
            <option value="">{{ t('smart.checklists.noEntity') }}</option>
            <option v-for="e in entities.data.value ?? []" :key="e.id" :value="e.id">{{ e.name }}</option>
          </select>
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="cl-due">{{ t('smart.checklists.due') }}</Label>
          <Input id="cl-due" v-model="dueDate" type="date" />
        </div>
      </div>
    </div>
    <template #footer>
      <Button variant="ghost" @click="open = false">{{ t('common.cancel') }}</Button>
      <Button :loading="saving" :disabled="!templateId && !name.trim()" @click="create">{{ t('smart.checklists.create') }}</Button>
    </template>
  </Dialog>
</template>
