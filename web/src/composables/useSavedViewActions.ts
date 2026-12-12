import type { Items, SavedView } from '@/api'
import * as api from '@/api'
import { deferredDelete, notify, notifyError } from '@/lib/notify'
import { queryClient } from '@/queries'
import { qk } from '@/queries/keys'
import { i18n } from '@/i18n'

const t = i18n.global.t

function setViews(next: (items: SavedView[]) => SavedView[]) {
  queryClient.setQueryData<Items<SavedView>>(qk.savedViews, (old) => (old ? { ...old, items: next(old.items) } : old))
}

async function refresh() {
  await queryClient.invalidateQueries({ queryKey: qk.savedViews })
}

export async function createSavedView(body: { name: string; query: string; view?: string; showInSidebar?: boolean; pinToDashboard?: boolean }) {
  try {
    const view = await api.savedViews.create(body)
    notify(t('views.saved', { name: view.name }))
    await refresh()
    return view
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
    return null
  }
}

export async function updateSavedView(id: string, body: Partial<SavedView>) {
  const current = queryClient.getQueryData<Items<SavedView>>(qk.savedViews)
  setViews((items) => items.map((v) => (v.id === id ? { ...v, ...body } : v)))
  try {
    await api.savedViews.update(id, body)
  } catch (err) {
    if (current) queryClient.setQueryData(qk.savedViews, current)
    notifyError(t('toasts.updateFailed'), err)
  } finally {
    void refresh()
  }
}

export function deleteSavedView(view: SavedView) {
  const current = queryClient.getQueryData<Items<SavedView>>(qk.savedViews)
  deferredDelete({
    message: t('views.deleted', { name: view.name }),
    ids: [view.id],
    hide: () => setViews((items) => items.filter((v) => v.id !== view.id)),
    restore: () => {
      if (current) queryClient.setQueryData(qk.savedViews, current)
    },
    commit: async () => {
      await api.savedViews.remove(view.id)
      await refresh()
    },
  })
}
