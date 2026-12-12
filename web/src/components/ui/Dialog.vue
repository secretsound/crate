<script setup lang="ts">
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
  DialogTrigger,
  VisuallyHidden,
} from 'reka-ui'
import { X } from '@lucide/vue'
import { computed, type HTMLAttributes } from 'vue'
import { useI18n } from 'vue-i18n'
import { cn } from '@/lib/utils'
import { useIsMobile } from '@/composables/useBreakpoints'

/**
 * Modal dialog on desktop, bottom sheet on mobile.
 */
const props = withDefaults(
  defineProps<{
    title: string
    description?: string
    size?: 'sm' | 'md' | 'lg' | 'xl'
    hideTitle?: boolean
    hideClose?: boolean
    class?: HTMLAttributes['class']
    bodyClass?: HTMLAttributes['class']
  }>(),
  { size: 'md' },
)
const open = defineModel<boolean>('open', { default: false })
const emit = defineEmits<{ openAutoFocus: [e: Event] }>()
const isMobile = useIsMobile()
const { t } = useI18n()

const widths = { sm: 'sm:max-w-sm', md: 'sm:max-w-md', lg: 'sm:max-w-xl', xl: 'sm:max-w-3xl' }

const contentClass = computed(() =>
  isMobile.value
    ? 'fixed inset-x-0 bottom-0 z-50 flex max-h-[92dvh] flex-col rounded-t-2xl border-t border-border bg-popover pb-safe shadow-lg outline-none data-[state=open]:animate-in data-[state=open]:slide-in-from-bottom data-[state=closed]:animate-out data-[state=closed]:slide-out-to-bottom duration-200'
    : cn(
        'fixed left-1/2 top-[12vh] z-50 flex max-h-[76vh] w-[calc(100%-2rem)] -translate-x-1/2 flex-col rounded-xl border border-border bg-popover shadow-lg outline-none',
        'data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=open]:zoom-in-[0.98] data-[state=open]:slide-in-from-top-1',
        'data-[state=closed]:animate-out data-[state=closed]:fade-out-0 data-[state=closed]:zoom-out-[0.98] duration-150',
        widths[props.size],
      ),
)
</script>

<template>
  <DialogRoot v-model:open="open">
    <DialogTrigger v-if="$slots.trigger" as-child><slot name="trigger" /></DialogTrigger>
    <DialogPortal>
      <DialogOverlay
        class="fixed inset-0 z-50 bg-overlay data-[state=open]:animate-in data-[state=open]:fade-in-0 data-[state=closed]:animate-out data-[state=closed]:fade-out-0 duration-150"
      />
      <DialogContent :class="cn(contentClass, props.class)" v-bind="description ? {} : { 'aria-describedby': undefined }" @open-auto-focus="emit('openAutoFocus', $event)">
        <div v-if="isMobile" class="mx-auto mt-2 h-1 w-10 shrink-0 rounded-full bg-border-strong" aria-hidden="true" />
        <component :is="hideTitle ? VisuallyHidden : 'div'">
          <div class="flex items-start gap-3 px-5 pt-4 pb-1 sm:pt-5">
            <div class="min-w-0 flex-1">
              <DialogTitle class="text-base font-semibold tracking-tight">{{ title }}</DialogTitle>
              <DialogDescription v-if="description" class="mt-1 text-sm text-muted-foreground">
                {{ description }}
              </DialogDescription>
            </div>
          </div>
        </component>
        <div :class="cn('min-h-0 flex-1 overflow-y-auto px-5 py-3 scrollbar-thin', bodyClass)">
          <slot />
        </div>
        <div
          v-if="$slots.footer"
          class="flex flex-col-reverse gap-2 border-t border-border px-5 py-3 sm:flex-row sm:justify-end"
        >
          <slot name="footer" />
        </div>
        <DialogClose
          v-if="!hideClose && !isMobile"
          class="absolute top-3.5 right-3.5 inline-flex size-8 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-hover hover:text-foreground"
          :aria-label="t('common.close')"
        >
          <X class="size-4" />
        </DialogClose>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
