import { useQuery } from '@tanstack/vue-query'
import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import * as api from '@/api'

/** Query keys for capture and organizing, kept out of the shared keys file. */
export const ck = {
  locations: ['locations'] as const,
  asnNext: ['asn', 'next'] as const,
  coverSheets: ['cover-sheets'] as const,
  retention: ['retention'] as const,
  retentionPolicies: ['retention', 'policies'] as const,
  retentionPresets: ['retention', 'presets'] as const,
  retentionPreview: ['retention', 'preview'] as const,
  retentionSettings: ['retention', 'settings'] as const,
  retentionFlags: ['retention', 'flags'] as const,
  scanners: ['scanners'] as const,
  scanStatus: (id: string) => ['scanners', id, 'status'] as const,
  telegram: ['sources', 'telegram'] as const,
  scanToFolder: ['sources', 'scan-to-folder'] as const,
}

export function useLocations() {
  return useQuery({ queryKey: ck.locations, queryFn: () => api.locations.list(), select: (d) => d.items, staleTime: 30_000 })
}

export function useNextAsn(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({ queryKey: ck.asnNext, queryFn: api.asn.next, enabled: () => toValue(enabled), staleTime: 0 })
}

export function useCoverSheets() {
  return useQuery({ queryKey: ck.coverSheets, queryFn: api.coverSheets.list, select: (d) => d.items })
}

export function useRetentionPolicies() {
  return useQuery({ queryKey: ck.retentionPolicies, queryFn: api.retention.policies, select: (d) => d.items })
}

export function useRetentionPresets() {
  return useQuery({ queryKey: ck.retentionPresets, queryFn: api.retention.presets, select: (d) => d.items, staleTime: 10 * 60_000 })
}

export function useRetentionPreview(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({ queryKey: ck.retentionPreview, queryFn: api.retention.preview, enabled: () => toValue(enabled) })
}

export function useRetentionSettings() {
  return useQuery({ queryKey: ck.retentionSettings, queryFn: api.retention.settings })
}

export function useRetentionFlags() {
  return useQuery({ queryKey: ck.retentionFlags, queryFn: api.retention.flags, select: (d) => d.items })
}

export function useScanners(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({ queryKey: ck.scanners, queryFn: api.scanners.list, select: (d) => d.items, enabled: () => toValue(enabled) })
}

export function useScannerStatus(id: MaybeRefOrGetter<string | undefined>) {
  return useQuery({
    queryKey: computed(() => ck.scanStatus(toValue(id) ?? '')),
    queryFn: () => api.scanners.status(toValue(id)!),
    enabled: () => !!toValue(id),
    staleTime: 15_000,
  })
}

export function useTelegram() {
  return useQuery({ queryKey: ck.telegram, queryFn: api.telegram.get })
}

export function useScanToFolder() {
  return useQuery({ queryKey: ck.scanToFolder, queryFn: api.scanToFolder.info })
}
