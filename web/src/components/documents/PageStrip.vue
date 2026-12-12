<script setup lang="ts">
import { RotateCw, Scissors, Trash2, UnfoldHorizontal } from '@lucide/vue'
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import * as api from '@/api'
import Button from '@/components/ui/Button.vue'
import { deletePage, mergeWithNext, movePage, rotatePage, toggleSplit, type PagePlan } from '@/lib/page-edit'
import { cn } from '@/lib/utils'

const props = withDefaults(defineProps<{ docId: string; plan: PagePlan; canMerge?: boolean }>(), { canMerge: false })
const emit = defineEmits<{ change: [plan: PagePlan]; mergeDocument: [] }>()
const { t } = useI18n()

const failed = ref(new Set<number>())
const dragFrom = ref(-1)

function change(next: PagePlan) {
  emit('change', next)
}

function onDrop(to: number) {
  if (dragFrom.value < 0) return
  change(movePage(props.plan, dragFrom.value, to))
  dragFrom.value = -1
}
</script>

<template>
  <div data-testid="page-strip" class="flex min-w-0 items-stretch" :aria-label="t('inbox.pages')">
    <div class="flex min-w-0 flex-1 gap-2 overflow-x-auto px-3 py-3 scrollbar-thin">
    <template v-for="(page, i) in plan.pages" :key="page.source">
      <div class="flex items-stretch">
        <div
          draggable="true"
          :class="
            cn(
              'flex w-24 shrink-0 flex-col rounded-lg border bg-card',
              page.blank ? 'border-dashed border-border-strong' : 'border-border',
            )
          "
          @dragstart="dragFrom = i"
          @dragover.prevent
          @drop.prevent="onDrop(i)"
        >
          <div class="relative flex h-28 items-center justify-center overflow-hidden rounded-t-lg bg-muted/60">
            <img
              v-if="!failed.has(page.source)"
              :src="api.documents.pageThumbnailUrl(docId, page.source)"
              :alt="t('inbox.pageNumber', { n: i + 1 })"
              class="max-h-full max-w-full object-contain transition-transform"
              :style="{ transform: `rotate(${page.rotate}deg)` }"
              @error="failed = new Set(failed).add(page.source)"
            />
            <span v-else class="text-lg font-semibold tabular text-muted-foreground">{{ i + 1 }}</span>
            <span
              v-if="page.blank"
              class="absolute bottom-1 left-1 rounded bg-background/90 px-1 text-[10px] font-medium text-muted-foreground"
              >{{ t('inbox.blank') }}</span
            >
          </div>
          <div class="flex items-center justify-between px-1 py-1">
            <span class="px-1 text-[11px] tabular text-muted-foreground">{{ i + 1 }}</span>
            <div class="flex">
              <Button variant="ghost" size="icon-sm" :aria-label="t('inbox.rotate')" @click="change(rotatePage(plan, i))">
                <RotateCw class="size-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                :aria-label="t('inbox.deletePage')"
                :disabled="plan.pages.length < 2"
                @click="change(deletePage(plan, i))"
              >
                <Trash2 class="size-3.5" />
              </Button>
            </div>
          </div>
        </div>
        <button
          v-if="i < plan.pages.length - 1"
          type="button"
          :class="
            cn(
              'mx-1 flex w-6 shrink-0 flex-col items-center justify-center rounded-md text-subtle-foreground hover:bg-hover hover:text-foreground',
              plan.splitAfter.includes(page.source) && 'bg-primary-soft text-primary-text',
            )
          "
          :aria-pressed="plan.splitAfter.includes(page.source)"
          :aria-label="plan.splitAfter.includes(page.source) ? t('inbox.mergeNext') : t('inbox.splitHere')"
          @click="change(plan.splitAfter.includes(page.source) ? mergeWithNext(plan, i) : toggleSplit(plan, i))"
        >
          <UnfoldHorizontal v-if="plan.splitAfter.includes(page.source)" class="size-3.5" />
          <Scissors v-else class="size-3.5" />
        </button>
      </div>
    </template>
    </div>
    <Button v-if="canMerge && plan.pages.length" variant="outline" size="sm" class="my-3 mr-3 shrink-0 self-center" @click="emit('mergeDocument')">
      <span class="hidden sm:inline">{{ t('inbox.mergeDoc') }}</span>
      <span class="sm:hidden">{{ t('inbox.mergeShort') }}</span>
    </Button>
  </div>
</template>
