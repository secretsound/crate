import { useQuery } from '@tanstack/vue-query'
import { automations, destinations, notifications } from '@/api/automations'
import { qk } from './keys'

export function useAutomations() {
  return useQuery({
    queryKey: qk.automations,
    queryFn: automations.list,
    select: (d) => d.items,
  })
}

export function useAutomationMeta() {
  return useQuery({ queryKey: qk.automationMeta, queryFn: automations.meta, staleTime: 60_000 })
}

export function useAutomationTemplates() {
  return useQuery({ queryKey: qk.automationTemplates, queryFn: automations.templates, select: (d) => d.items, staleTime: Infinity })
}

export function useDestinations() {
  return useQuery({ queryKey: qk.destinations, queryFn: destinations.list, select: (d) => d.items })
}

export function useDestinationProviders() {
  return useQuery({
    queryKey: qk.destinationProviders,
    queryFn: destinations.providers,
    select: (d) => d.items,
    staleTime: Infinity,
  })
}

export function useNotifications() {
  return useQuery({
    queryKey: qk.notifications,
    queryFn: () => notifications.list(false),
    refetchInterval: 30_000,
  })
}

export function useNotificationPreferences() {
  return useQuery({ queryKey: qk.notificationPrefs, queryFn: notifications.preferences })
}
