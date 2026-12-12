<script setup lang="ts">
import { Bookmark, MoreHorizontal, Pin, PinOff, Trash2 } from '@lucide/vue'
import { DropdownMenuRoot, DropdownMenuTrigger } from 'reka-ui'
import { useI18n } from 'vue-i18n'
import type { SavedView } from '@/api'
import Button from '@/components/ui/Button.vue'
import DropdownMenuContent from '@/components/ui/DropdownMenuContent.vue'
import DropdownMenuItem from '@/components/ui/DropdownMenuItem.vue'
import { deleteSavedView, updateSavedView } from '@/composables/useSavedViewActions'
import { useRoute } from 'vue-router'
import NavItem from './NavItem.vue'
import { savedViewMatches } from './nav'

const props = defineProps<{ view: SavedView; collapsed?: boolean }>()
const { t } = useI18n()
const route = useRoute()

function href(view: SavedView) {
  const q = view.query.replace(/^\?/, '')
  return q ? `/documents?${q}` : '/documents'
}
</script>

<template>
  <div class="group relative">
    <NavItem
      :to="href(view)"
      :icon="Bookmark"
      :label="view.name"
      :badge="view.count"
      :collapsed="collapsed"
      :active="savedViewMatches(view.query, route.path, route.query)"
    />
    <DropdownMenuRoot v-if="!collapsed">
      <DropdownMenuTrigger as-child>
        <Button
          variant="ghost"
          size="icon-sm"
          class="absolute top-0.5 right-1 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100"
          :aria-label="t('views.actions', { name: view.name })"
        >
          <MoreHorizontal class="size-3.5" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem @select="updateSavedView(props.view.id, { pinToDashboard: !props.view.pinToDashboard })">
          <PinOff v-if="view.pinToDashboard" class="size-4" />
          <Pin v-else class="size-4" />
          {{ view.pinToDashboard ? t('views.unpin') : t('views.pin') }}
        </DropdownMenuItem>
        <DropdownMenuItem destructive @select="deleteSavedView(view)">
          <Trash2 class="size-4" />
          {{ t('common.delete') }}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenuRoot>
  </div>
</template>
