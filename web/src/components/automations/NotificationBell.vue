<script setup lang="ts">
import { PopoverRoot, PopoverTrigger } from 'reka-ui'
import { Bell } from '@lucide/vue'
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { notifications } from '@/api/automations'
import Button from '@/components/ui/Button.vue'
import PopoverContent from '@/components/ui/PopoverContent.vue'
import { formatRelative } from '@/lib/format'
import { queryClient } from '@/queries'
import { useNotifications } from '@/queries/automations'
import { qk } from '@/queries/keys'

const { t, locale } = useI18n()
const router = useRouter()
const query = useNotifications()
const unread = computed(() => query.data.value?.unreadCount ?? 0)
const items = computed(() => query.data.value?.items ?? [])

async function openItem(id: string, link: string) {
  try {
    await notifications.markRead({ ids: [id] })
    await queryClient.invalidateQueries({ queryKey: qk.notifications })
  } catch {
    // still navigate
  }
  if (link.startsWith('/')) await router.push(link)
  else if (link) window.open(link, '_blank', 'noopener')
}

async function markAll() {
  await notifications.markRead({ all: true })
  await queryClient.invalidateQueries({ queryKey: qk.notifications })
}
</script>

<template>
  <PopoverRoot>
    <PopoverTrigger as-child>
      <Button variant="ghost" size="icon" class="relative" :aria-label="t('automations.bell')">
        <Bell class="size-[18px]" />
        <span
          v-if="unread"
          class="absolute top-1 right-1 flex min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[10px] leading-4 font-semibold text-primary-foreground"
        >
          {{ unread > 9 ? '9+' : unread }}
        </span>
      </Button>
    </PopoverTrigger>
    <PopoverContent align="end" class="w-[min(22rem,calc(100vw-1.5rem))] p-0">
      <div class="flex items-center justify-between gap-2 border-b border-border px-3 py-2">
        <p class="text-sm font-semibold">{{ t('automations.bell') }}</p>
        <button
          v-if="unread"
          type="button"
          class="text-xs font-medium text-primary-text hover:underline"
          @click="markAll"
        >
          {{ t('automations.markAllRead') }}
        </button>
      </div>
      <p v-if="query.isPending.value" class="px-3 py-6 text-center text-sm text-muted-foreground">{{ t('common.loading') }}</p>
      <div v-else-if="!items.length" class="px-3 py-8 text-center">
        <p class="text-sm font-medium">{{ t('automations.noNotifications') }}</p>
        <p class="mt-1 text-xs text-muted-foreground">{{ t('automations.noNotificationsBody') }}</p>
      </div>
      <ul v-else class="max-h-96 overflow-y-auto">
        <li v-for="item in items" :key="item.id">
          <button
            type="button"
            class="flex w-full flex-col gap-0.5 px-3 py-2.5 text-left hover:bg-hover"
            :class="!item.readAt && 'bg-primary-soft/40'"
            @click="openItem(item.id, item.link)"
          >
            <span class="text-sm font-medium">{{ item.title }}</span>
            <span v-if="item.body" class="line-clamp-2 text-xs text-muted-foreground">{{ item.body }}</span>
            <span class="text-[11px] text-subtle-foreground">{{ formatRelative(item.createdAt, locale) }}</span>
          </button>
        </li>
      </ul>
      <div class="border-t border-border px-3 py-2">
        <RouterLink to="/automations/destinations#preferences" class="text-xs font-medium text-primary-text hover:underline">
          {{ t('automations.preferences') }}
        </RouterLink>
      </div>
    </PopoverContent>
  </PopoverRoot>
</template>
