import { useMutation, useQuery, useQueryClient } from '@tanstack/vue-query'
import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import * as api from '@/api'
import type { AuditQuery, CreateShare, ID, InviteGuest, SpaceRole } from '@/api'
import { qk } from './keys'

/** Query keys for spaces, sharing, guests, audit and passkeys. */
export const ak = {
  spaces: ['spaces'] as const,
  allSpaces: ['spaces', 'all'] as const,
  directory: ['directory'] as const,
  shares: ['shares'] as const,
  documentShares: (id: ID) => ['shares', 'document', id] as const,
  guests: ['guests'] as const,
  receipts: (id: ID) => ['guests', id, 'receipts'] as const,
  audit: (q: AuditQuery) => ['audit', q] as const,
  auditActions: ['audit', 'actions'] as const,
  activity: (id: ID) => ['documents', 'activity', id] as const,
  passkeys: ['passkeys'] as const,
  sourceDefaults: ['source-defaults'] as const,
  sourceAccess: (kind: string, id: ID) => ['source-access', kind, id] as const,
}

// ---- spaces

export function useSpaces(all: MaybeRefOrGetter<boolean> = false) {
  return useQuery({
    queryKey: computed(() => (toValue(all) ? ak.allSpaces : ak.spaces)),
    queryFn: () => api.spaces.list(toValue(all)),
    staleTime: 60_000,
  })
}

export function useDirectory(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: ak.directory,
    queryFn: api.spaces.directory,
    select: (d) => d.items,
    enabled: () => toValue(enabled),
    staleTime: 60_000,
  })
}

/** Everything that depends on the visible spaces refetches after a change. */
function useSpaceInvalidation() {
  const qc = useQueryClient()
  return () => qc.invalidateQueries()
}

export function useSwitchSpace() {
  const invalidate = useSpaceInvalidation()
  return useMutation({
    mutationFn: async (spaceId: ID | null) => {
      await api.spaces.setActive(spaceId)
      api.setActiveSpaceFilter(spaceId)
    },
    onSuccess: invalidate,
  })
}

export function useSpaceMutations() {
  const qc = useQueryClient()
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ak.spaces })
    qc.invalidateQueries({ queryKey: qk.folders })
    qc.invalidateQueries({ queryKey: qk.tags })
  }
  return {
    create: useMutation({ mutationFn: api.spaces.create, onSuccess: refresh }),
    update: useMutation({
      mutationFn: (v: { id: ID; name?: string; asnPrefix?: string; color?: string }) => api.spaces.update(v.id, v),
      onSuccess: refresh,
    }),
    remove: useMutation({ mutationFn: (v: { id: ID; moveTo?: ID }) => api.spaces.remove(v.id, v.moveTo), onSuccess: () => qc.invalidateQueries() }),
    setMember: useMutation({
      mutationFn: (v: { id: ID; userId: ID; role: SpaceRole }) => api.spaces.setMember(v.id, v.userId, v.role),
      onSuccess: refresh,
    }),
    removeMember: useMutation({ mutationFn: (v: { id: ID; userId: ID }) => api.spaces.removeMember(v.id, v.userId), onSuccess: refresh }),
  }
}

// ---- source owner / space

export function useSourceDefaults() {
  return useQuery({ queryKey: ak.sourceDefaults, queryFn: api.sourceAccess.defaults, select: (d) => d.items })
}

export function useSourceAccess(kind: MaybeRefOrGetter<string>, id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => ak.sourceAccess(toValue(kind), toValue(id) ?? '')),
    queryFn: () => api.sourceAccess.get(toValue(kind), toValue(id)!),
    enabled: () => !!toValue(id),
  })
}

// ---- share links

export function useShares(all: MaybeRefOrGetter<boolean> = false) {
  return useQuery({
    queryKey: computed(() => [...ak.shares, toValue(all)] as const),
    queryFn: () => api.shares.list({ all: toValue(all) || undefined }),
    select: (d) => d.items,
  })
}

export function useDocumentShares(id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => ak.documentShares(toValue(id) ?? '')),
    queryFn: () => api.shares.list({ documentId: toValue(id)! }),
    select: (d) => d.items,
    enabled: () => !!toValue(id),
  })
}

export function useShareMutations() {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: ak.shares })
  return {
    create: useMutation({ mutationFn: (b: CreateShare) => api.shares.create(b), onSuccess: refresh }),
    revoke: useMutation({ mutationFn: (v: { id: ID; permanent?: boolean }) => api.shares.revoke(v.id, v.permanent), onSuccess: refresh }),
  }
}

// ---- guests

export function useGuests() {
  return useQuery({ queryKey: ak.guests, queryFn: api.guests.list, select: (d) => d.items })
}

export function useGuestReceipts(id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => ak.receipts(toValue(id) ?? '')),
    queryFn: () => api.guests.receipts(toValue(id)!),
    select: (d) => d.items,
    enabled: () => !!toValue(id),
  })
}

export function useGuestMutations() {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: ak.guests })
  return {
    invite: useMutation({ mutationFn: (b: InviteGuest) => api.guests.invite(b), onSuccess: refresh }),
    extend: useMutation({ mutationFn: (v: { id: ID; expiresAt: string }) => api.guests.extend(v.id, v.expiresAt), onSuccess: refresh }),
    revoke: useMutation({ mutationFn: (id: ID) => api.guests.revoke(id), onSuccess: refresh }),
    newLink: useMutation({ mutationFn: (v: { id: ID; sendEmail?: boolean }) => api.guests.newLink(v.id, v.sendEmail) }),
  }
}

// ---- audit

export function useAuditLog(query: MaybeRefOrGetter<AuditQuery>) {
  return useQuery({
    queryKey: computed(() => ak.audit(toValue(query))),
    queryFn: () => api.audit.list(toValue(query)),
    placeholderData: (prev) => prev,
  })
}

export function useAuditActions() {
  return useQuery({ queryKey: ak.auditActions, queryFn: api.audit.actions, select: (d) => d.items, staleTime: 5 * 60_000 })
}

export function useDocumentActivity(id: MaybeRefOrGetter<ID | undefined>, enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: computed(() => ak.activity(toValue(id) ?? '')),
    queryFn: () => api.audit.forDocument(toValue(id)!),
    enabled: () => !!toValue(id) && toValue(enabled),
  })
}

// ---- passkeys

export function usePasskeys() {
  return useQuery({ queryKey: ak.passkeys, queryFn: api.passkeys.list, select: (d) => d.items })
}

// ---- single sign-on

export const sk = {
  providers: ['auth-providers'] as const,
  admin: ['admin-sso'] as const,
  identities: ['sso-identities'] as const,
}

/** Public sign-in options for the login page. */
export function useProviders() {
  return useQuery({ queryKey: sk.providers, queryFn: api.sso.providers, staleTime: 30_000, retry: false })
}

export function useSSOSettings() {
  return useQuery({ queryKey: sk.admin, queryFn: api.sso.get })
}

export function useSaveSSO() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: api.SSOWrite) => api.sso.save(body),
    onSuccess: (view) => {
      qc.setQueryData(sk.admin, view)
      void qc.invalidateQueries({ queryKey: sk.providers })
    },
  })
}

export function useIdentities() {
  return useQuery({ queryKey: sk.identities, queryFn: api.sso.identities })
}
