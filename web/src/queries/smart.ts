import { useQuery } from '@tanstack/vue-query'
import { computed, toValue, type MaybeRefOrGetter } from 'vue'
import { calendarFeeds, checklists, facts, gaps, ocrEngines, pii, starterPacks, translations, versionTexts, voiceSettings, yearInReview, type DocumentTranslations, type GapState } from '@/api/smart'
import type { ID } from '@/api/types'

/** Query keys for the smart extras, kept out of the shared keys file. */
export const sk = {
  calendarFeeds: ['smart', 'calendar-feeds'] as const,
  facts: (docId: ID) => ['documents', 'facts', docId] as const,
  extraction: (kindId: ID) => ['smart', 'extraction', kindId] as const,
  gaps: (status: string) => ['smart', 'gaps', status] as const,
  gapsAll: ['smart', 'gaps'] as const,
  translations: (docId: ID) => ['documents', 'translations', docId] as const,
  translation: (docId: ID, lang: string) => ['documents', 'translations', docId, lang] as const,
  year: (year: number) => ['smart', 'year', year] as const,
  checklists: ['smart', 'checklists'] as const,
  checklist: (id: ID) => ['smart', 'checklists', id] as const,
  checklistTemplates: (lang: string) => ['smart', 'checklist-templates', lang] as const,
}

export function useCalendarFeeds() {
  return useQuery({ queryKey: sk.calendarFeeds, queryFn: calendarFeeds.list, select: (d) => d.items })
}

export function useDocumentFacts(docId: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => sk.facts(toValue(docId) ?? '')),
    queryFn: () => facts.get(toValue(docId)!),
    enabled: () => !!toValue(docId),
  })
}

export function useKindExtraction(kindId: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => sk.extraction(toValue(kindId) ?? '')),
    queryFn: () => facts.extraction(toValue(kindId)!),
    enabled: () => !!toValue(kindId),
  })
}

export function useGaps(status: MaybeRefOrGetter<GapState | 'all'> = 'open') {
  return useQuery({
    queryKey: computed(() => sk.gaps(toValue(status))),
    queryFn: () => gaps.list(toValue(status)),
  })
}

export function useChecklists() {
  return useQuery({ queryKey: sk.checklists, queryFn: checklists.list, select: (d) => d.items })
}

export function useChecklist(id: MaybeRefOrGetter<ID | undefined>) {
  return useQuery({
    queryKey: computed(() => sk.checklist(toValue(id) ?? '')),
    queryFn: () => checklists.get(toValue(id)!),
    enabled: () => !!toValue(id),
  })
}

export function useChecklistTemplates(lang: MaybeRefOrGetter<string>) {
  return useQuery({
    queryKey: computed(() => sk.checklistTemplates(toValue(lang))),
    queryFn: () => checklists.templates(toValue(lang)),
    select: (d) => d.items,
    staleTime: 5 * 60_000,
  })
}

export function useYearInReview(year: MaybeRefOrGetter<number>) {
  return useQuery({
    queryKey: computed(() => sk.year(toValue(year))),
    queryFn: () => yearInReview.get(toValue(year)),
    staleTime: 60_000,
  })
}

/** The document's translations; polls while one is still running. */
export function useDocumentTranslations(docId: MaybeRefOrGetter<ID | undefined>, enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: computed(() => sk.translations(toValue(docId) ?? '')),
    queryFn: () => translations.list(toValue(docId)!),
    enabled: () => !!toValue(docId) && toValue(enabled),
    refetchInterval: (q) => {
      const data = q.state.data as DocumentTranslations | undefined
      return data?.translations.some((t) => t.status === 'pending' || t.status === 'running') ? 1500 : false
    },
  })
}

export function useTranslation(docId: MaybeRefOrGetter<ID | undefined>, lang: MaybeRefOrGetter<string | undefined>, version: MaybeRefOrGetter<string | undefined>) {
  return useQuery({
    queryKey: computed(() => [...sk.translation(toValue(docId) ?? '', toValue(lang) ?? ''), toValue(version) ?? ''] as const),
    queryFn: () => translations.get(toValue(docId)!, toValue(lang)!),
    enabled: () => !!toValue(docId) && !!toValue(lang),
  })
}

export function useVersionText(docId: MaybeRefOrGetter<ID | undefined>, version: MaybeRefOrGetter<number | undefined>) {
  return useQuery({
    queryKey: computed(() => ['documents', 'version-text', toValue(docId) ?? '', toValue(version) ?? 0] as const),
    queryFn: () => versionTexts.get(toValue(docId)!, toValue(version)!),
    enabled: () => !!toValue(docId) && !!toValue(version),
    staleTime: 60_000,
  })
}

/** Personal data in a document. `version` (the update time) refreshes it after an edit or redaction. */
export function usePii(docId: MaybeRefOrGetter<ID | undefined>, version: MaybeRefOrGetter<string | undefined>, enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({
    queryKey: computed(() => ['documents', 'pii', toValue(docId) ?? '', toValue(version) ?? ''] as const),
    queryFn: () => pii.get(toValue(docId)!),
    enabled: () => !!toValue(docId) && toValue(enabled),
    staleTime: 60_000,
    retry: false,
  })
}

export function useStarterPacks(enabled: MaybeRefOrGetter<boolean> = true) {
  return useQuery({ queryKey: ['smart', 'starter-packs'] as const, queryFn: starterPacks.list, enabled: () => toValue(enabled), staleTime: 60_000 })
}

export function useStarterPackPreview(id: MaybeRefOrGetter<string | undefined>) {
  return useQuery({
    queryKey: computed(() => ['smart', 'starter-packs', toValue(id) ?? '', 'preview'] as const),
    queryFn: () => starterPacks.preview(toValue(id)!),
    enabled: () => !!toValue(id),
  })
}

export function useOcrEngines() {
  return useQuery({ queryKey: ['smart', 'ocr-engines'] as const, queryFn: ocrEngines.get })
}

export function useVoiceSettings() {
  return useQuery({ queryKey: ['smart', 'voice-settings'] as const, queryFn: voiceSettings.get })
}
