import { useQuery } from '@tanstack/vue-query'
import { toValue, type MaybeRefOrGetter } from 'vue'
import { reliability } from '@/api/reliability'

/** Query keys for the reliability features, kept out of the shared keys file. */
export const rk = {
  config: ['system', 'config'] as const,
  resources: ['system', 'resources'] as const,
  health: ['system', 'health'] as const,
  integrity: ['system', 'integrity'] as const,
  sidecars: ['system', 'sidecars'] as const,
  updates: ['system', 'updates'] as const,
  backupConfig: ['backups', 'config'] as const,
  backups: ['backups', 'list'] as const,
  backupRemotes: ['backups', 'remotes'] as const,
}

export function useSystemConfig() {
  return useQuery({ queryKey: rk.config, queryFn: reliability.config })
}

export function useSystemResources() {
  return useQuery({ queryKey: rk.resources, queryFn: reliability.resources, refetchInterval: 5_000 })
}

/** Warnings for the home page (administrators only). */
export function useSystemHealth(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: rk.health,
    queryFn: reliability.health,
    enabled: () => toValue(enabled),
    refetchInterval: 5 * 60_000,
    staleTime: 60_000,
  })
}

export function useIntegrity() {
  return useQuery({
    queryKey: rk.integrity,
    queryFn: reliability.integrity,
    refetchInterval: (q) => (q.state.data?.progress.running ? 1_500 : 30_000),
  })
}

export function useSidecars() {
  return useQuery({
    queryKey: rk.sidecars,
    queryFn: reliability.sidecars,
    refetchInterval: (q) => (q.state.data?.running ? 1_500 : false),
  })
}

export function useUpdateStatus() {
  return useQuery({ queryKey: rk.updates, queryFn: reliability.updates })
}

export function useBackupConfig() {
  return useQuery({ queryKey: rk.backupConfig, queryFn: reliability.backups.config })
}

export function useBackups() {
  return useQuery({
    queryKey: rk.backups,
    queryFn: reliability.backups.list,
    refetchInterval: (q) => (q.state.data?.running ? 1_500 : 30_000),
  })
}

export function useBackupRemotes() {
  return useQuery({ queryKey: rk.backupRemotes, queryFn: reliability.backups.remotes, select: (d) => d.items })
}
