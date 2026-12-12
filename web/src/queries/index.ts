import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/vue-query'
import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import * as api from '@/api'
import type { Correspondent, DocumentListParams, DocumentType, Folder, ID, SearchParams, Tag } from '@/api'
import { withoutPending } from '@/lib/pending'
import { qk } from './keys'

export { qk } from './keys'
export { queryClient } from './client'

export function useSetupStatus() {
  return useQuery({ queryKey: qk.setupStatus, queryFn: api.setup.status, staleTime: Infinity })
}

export function useMe() {
  return useQuery({ queryKey: qk.me, queryFn: api.auth.me, staleTime: 5 * 60_000 })
}

export const PAGE_SIZE = 100

export function useDocumentList(params: MaybeRefOrGetter<DocumentListParams>, enabled: MaybeRefOrGetter<boolean> = true) {
  return useInfiniteQuery({
    queryKey: computed(() => qk.documentList(toValue(params))),
    queryFn: ({ pageParam, signal }) =>
      api.documents.list({ limit: PAGE_SIZE, ...toValue(params), cursor: pageParam ?? undefined }, signal),
    initialPageParam: null as string | null,
    getNextPageParam: (last) => last.nextCursor,
    placeholderData: keepPreviousData,
    enabled: () => toValue(enabled),
  })
}

export function useDocument(id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => qk.document(toValue(id) ?? '')),
    queryFn: () => api.documents.get(toValue(id)!),
    enabled: () => !!toValue(id),
  })
}

export function useDocumentContent(id: MaybeRefOrGetter<ID | undefined>, enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: computed(() => qk.content(toValue(id) ?? '')),
    queryFn: () => api.documents.content(toValue(id)!),
    enabled: () => !!toValue(id) && toValue(enabled),
  })
}

export function useTrash() {
  return useQuery({ queryKey: qk.trash, queryFn: api.documents.trash, select: (d) => d.items })
}

function byName<T extends { name: string }>(items: T[]) {
  return [...items].sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' }))
}

function indexed<T extends { id: ID; name: string }>(items: T[] | undefined) {
  const list = byName(items ?? [])
  return { list, byId: new Map(list.map((i) => [i.id, i])) }
}

export function useFolders() {
  return useQuery({ queryKey: qk.folders, queryFn: api.folders.list, select: (d): Folder[] => withoutPending(d.items), staleTime: 60_000 })
}

export function useTags() {
  return useQuery({ queryKey: qk.tags, queryFn: api.tags.list, select: (d): Tag[] => byName(withoutPending(d.items)), staleTime: 60_000 })
}

export function useCorrespondents() {
  return useQuery({
    queryKey: qk.correspondents,
    queryFn: api.correspondents.list,
    select: (d): Correspondent[] => byName(withoutPending(d.items)),
    staleTime: 60_000,
  })
}

export function useDocumentTypes() {
  return useQuery({
    queryKey: qk.documentTypes,
    queryFn: api.documentTypes.list,
    select: (d): DocumentType[] => byName(withoutPending(d.items)),
    staleTime: 60_000,
  })
}

/** All lookup tables at once, indexed by id, for rendering document metadata. */
export function useLookups() {
  const folders = useFolders()
  const tags = useTags()
  const correspondents = useCorrespondents()
  const documentTypes = useDocumentTypes()
  return computed(() => ({
    folders: indexed(folders.data.value),
    tags: indexed(tags.data.value),
    correspondents: indexed(correspondents.data.value),
    documentTypes: indexed(documentTypes.data.value),
  }))
}

export function useStats() {
  return useQuery({ queryKey: qk.stats, queryFn: api.stats.get })
}

export function useSearch(params: MaybeRefOrGetter<SearchParams>) {
  return useQuery({
    queryKey: computed(() => qk.search(toValue(params))),
    queryFn: ({ signal }) => api.search.query(toValue(params), signal),
    enabled: () => toValue(params).q.trim().length > 0,
    placeholderData: keepPreviousData,
    staleTime: 10_000,
  })
}

export {
  useAutomations,
  useAutomationMeta,
  useAutomationTemplates,
  useDestinations,
  useDestinationProviders,
  useNotifications,
  useNotificationPreferences,
} from './automations'

export function useSystemStatus(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: qk.systemStatus,
    queryFn: api.system.status,
    enabled: () => toValue(enabled),
    refetchInterval: 15_000,
  })
}

export function useFields() {
  return useQuery({ queryKey: qk.fields, queryFn: api.fields.list, select: (d) => d.items, staleTime: 60_000 })
}

export function useKindFields(id: MaybeRefOrGetter<ID | null | undefined>) {
  return useQuery({
    queryKey: computed(() => qk.kindFields(toValue(id) ?? '')),
    queryFn: () => api.fields.forKind(toValue(id)!),
    select: (d) => d.items,
    enabled: () => !!toValue(id),
  })
}

export function useEntities() {
  return useQuery({ queryKey: qk.entities, queryFn: api.entities.list, select: (d) => d.items, staleTime: 60_000 })
}

export function useSavedViews() {
  return useQuery({
    queryKey: qk.savedViews,
    queryFn: () => api.savedViews.list(true),
    select: (d) => d.items,
    staleTime: 30_000,
  })
}

export function usePages(id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => qk.pages(toValue(id) ?? '')),
    queryFn: () => api.documents.pages(toValue(id)!),
    select: (d) => d.items,
    enabled: () => !!toValue(id),
  })
}

export function useVersions(id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => qk.versions(toValue(id) ?? '')),
    queryFn: () => api.documents.versions(toValue(id)!),
    select: (d) => d.items,
    enabled: () => !!toValue(id),
  })
}

export function useRelations(id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => qk.relations(toValue(id) ?? '')),
    queryFn: () => api.documents.relations(toValue(id)!),
    select: (d) => d.items,
    enabled: () => !!toValue(id),
  })
}

export function useSourcesStatus(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: qk.sourcesStatus,
    queryFn: () => api.sources.status(),
    enabled: () => toValue(enabled),
    retry: false,
  })
}
