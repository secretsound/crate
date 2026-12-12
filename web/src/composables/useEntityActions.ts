import * as api from '@/api'
import type { Entity, EntityType, Items } from '@/api'
import { i18n } from '@/i18n'
import { notifyError } from '@/lib/notify'
import { queryClient as qc } from '@/queries/client'
import { qk } from '@/queries/keys'

const t = i18n.global.t

export async function createEntity(name: string, type: EntityType): Promise<Entity | null> {
  try {
    const item = await api.entities.create({ name: name.trim(), type })
    qc.setQueryData<Items<Entity>>(qk.entities, (old) => (old ? { items: [...old.items, item] } : old))
    void qc.invalidateQueries({ queryKey: qk.entities })
    return item
  } catch (err) {
    notifyError(t('toasts.updateFailed'), err)
    return null
  }
}
