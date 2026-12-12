import {
  Download,
  ExternalLink,
  FolderInput,
  Shapes,
  SquareCheck,
  SquareArrowOutUpRight,
  Tag,
  TagsIcon,
  Trash2,
  Users,
} from '@lucide/vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import * as api from '@/api'
import type { ID } from '@/api'
import type { MenuAction } from '@/components/ui/actions'
import type { Selection } from './useSelection'
import { useBulk } from '@/stores/bulk'
import { trashDocuments } from './useDocumentActions'

/** Builds the action list for one or more documents (context menu, "more" menu, bulk bar). */
export function useDocumentMenu() {
  const { t } = useI18n()
  const router = useRouter()
  const bulk = useBulk()

  function actionsFor(ids: ID[], opts: { onDone?: () => void; includeOpen?: boolean; selection?: Selection } = {}): MenuAction[] {
    const single = ids.length === 1 ? ids[0]! : null
    const done = opts.onDone
    const out: MenuAction[] = []
    if (single && opts.includeOpen !== false) {
      out.push(
        { id: 'open', label: t('actions.open'), icon: SquareArrowOutUpRight, onSelect: () => void router.push(`/documents/${single}`) },
        {
          id: 'open-tab',
          label: t('actions.openNewTab'),
          icon: ExternalLink,
          onSelect: () => window.open(router.resolve(`/documents/${single}`).href, '_blank', 'noopener'),
        },
        {
          id: 'download',
          label: t('actions.download'),
          icon: Download,
          onSelect: () => window.open(api.documents.downloadUrl(single, true), '_blank'),
        },
      )
    }
    const selection = opts.selection
    if (single && selection && !selection.isSelected(single)) {
      out.push({ id: 'select', label: t('actions.select'), icon: SquareCheck, onSelect: () => selection.toggle(single) })
    }
    out.push(
      { id: 'move', label: t('actions.moveTo'), icon: FolderInput, separatorBefore: true, onSelect: () => bulk.open('move', ids, done) },
      { id: 'tags', label: t('actions.addTags'), icon: Tag, onSelect: () => bulk.open('addTags', ids, done) },
      { id: 'untag', label: t('actions.removeTags'), icon: TagsIcon, onSelect: () => bulk.open('removeTags', ids, done) },
      { id: 'from', label: t('actions.setFrom'), icon: Users, onSelect: () => bulk.open('correspondent', ids, done) },
      { id: 'kind', label: t('actions.setKind'), icon: Shapes, onSelect: () => bulk.open('documentType', ids, done) },
      {
        id: 'delete',
        label: t('actions.delete'),
        icon: Trash2,
        destructive: true,
        separatorBefore: true,
        shortcut: 'Del',
        onSelect: () => {
          void trashDocuments(ids)
          done?.()
        },
      },
    )
    return out
  }

  return { actionsFor }
}
