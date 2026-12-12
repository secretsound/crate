import { keepPreviousData, useQuery } from '@tanstack/vue-query'
import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { ApiError } from '@/api/client'
import type { ID } from '@/api'
import { getGraph, getSimilar, type GraphParams } from '@/api/graph'

function retryGraph(failureCount: number, error: unknown) {
  if (error instanceof ApiError && (error.status === 404 || error.status === 501)) return false
  return failureCount < 1
}

export function useSimilarityGraph(params: MaybeRefOrGetter<GraphParams>, enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: computed(() => ['documents', 'graph', toValue(params)] as const),
    queryFn: ({ signal }) => getGraph(toValue(params), signal),
    enabled: () => toValue(enabled),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    retry: retryGraph,
  })
}

export function useSimilarDocuments(id: MaybeRefOrGetter<ID | undefined>, enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: computed(() => ['documents', 'similar', toValue(id) ?? ''] as const),
    queryFn: ({ signal }) => getSimilar(toValue(id)!, signal),
    enabled: () => !!toValue(id) && toValue(enabled),
    staleTime: 30_000,
    retry: retryGraph,
  })
}
