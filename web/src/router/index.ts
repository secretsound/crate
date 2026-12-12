import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import * as api from '@/api'
import { ApiError } from '@/api'
import { BASE_PATH } from '@/lib/base'
import { queryClient } from '@/queries/client'
import { qk } from '@/queries/keys'
import { setActiveSpaceFilter } from '@/api/access'

declare module 'vue-router' {
  interface RouteMeta {
    public?: boolean
    title?: string
    /** Browse location kind for BrowsePage. */
    location?: 'all' | 'inbox' | 'folder'
    /** Only administrators may open the route. */
    admin?: boolean
  }
}

const routes: RouteRecordRaw[] = [
  {
    path: '/',
    component: () => import('@/components/layout/AppShell.vue'),
    children: [
      { path: '', name: 'home', component: () => import('@/pages/HomePage.vue'), meta: { title: 'nav.home' } },
      {
        path: 'inbox',
        name: 'inbox',
        component: () => import('@/pages/InboxPage.vue'),
        meta: { title: 'nav.inbox' },
      },
      {
        path: 'documents',
        name: 'documents',
        component: () => import('@/pages/BrowsePage.vue'),
        meta: { title: 'nav.allDocuments', location: 'all' },
      },
      {
        path: 'folders/:folderId?',
        name: 'folders',
        component: () => import('@/pages/BrowsePage.vue'),
        meta: { title: 'nav.folders', location: 'folder' },
      },
      {
        path: 'documents/:id',
        name: 'document',
        component: () => import('@/pages/DocumentPage.vue'),
      },
      { path: 'search', name: 'search', component: () => import('@/pages/SearchPage.vue'), meta: { title: 'nav.search' } },
      { path: 'tags', name: 'tags', component: () => import('@/pages/TagsPage.vue'), meta: { title: 'nav.tags' } },
      {
        path: 'correspondents',
        name: 'correspondents',
        component: () => import('@/pages/CorrespondentsPage.vue'),
        meta: { title: 'nav.correspondents' },
      },
      {
        path: 'kinds',
        name: 'kinds',
        component: () => import('@/pages/DocumentTypesPage.vue'),
        meta: { title: 'nav.documentTypes' },
      },
      { path: 'entities', name: 'entities', component: () => import('@/pages/EntitiesPage.vue'), meta: { title: 'nav.entities' } },
      { path: 'labels', name: 'labels', component: () => import('@/pages/LabelsPage.vue'), meta: { title: 'nav.labels' } },
      { path: 'cover-sheets', name: 'cover-sheets', component: () => import('@/pages/CoverSheetsPage.vue'), meta: { title: 'nav.coverSheets' } },
      { path: 'retention', name: 'retention', component: () => import('@/pages/RetentionPage.vue'), meta: { title: 'nav.retention' } },
      { path: 'asn/:n', name: 'asn', component: () => import('@/pages/AsnResolvePage.vue'), meta: { title: 'capture.asn.title' } },
      { path: 'people', redirect: (to) => ({ path: '/entities', query: to.query }) },
      { path: 'fields', name: 'fields', component: () => import('@/pages/FieldsPage.vue'), meta: { title: 'nav.fields' } },
      { path: 'gaps', name: 'gaps', component: () => import('@/pages/GapsPage.vue'), meta: { title: 'smart.gaps.title' } },
      { path: 'year-in-review', redirect: () => `/year-in-review/${new Date().getFullYear()}` },
      { path: 'year-in-review/:year', name: 'year-in-review', component: () => import('@/pages/YearInReviewPage.vue'), meta: { title: 'smart.year.navTitle' } },
      { path: 'checklists', name: 'checklists', component: () => import('@/pages/ChecklistsPage.vue'), meta: { title: 'smart.checklists.title' } },
      { path: 'checklists/:id', name: 'checklist', component: () => import('@/pages/ChecklistDetailPage.vue'), meta: { title: 'smart.checklists.title' } },
      { path: 'duplicates', name: 'duplicates', component: () => import('@/pages/DuplicatesPage.vue'), meta: { title: 'nav.duplicates' } },
      {
        path: 'duplicates/:id',
        name: 'duplicate',
        component: () => import('@/pages/DuplicateComparePage.vue'),
        meta: { title: 'duplicates.compare' },
      },
      { path: 'jobs', redirect: (to) => ({ name: 'jobs', query: to.query }) },
      { path: 'admin', redirect: { name: 'admin-users' } },
      {
        path: 'admin/users',
        name: 'admin-users',
        component: () => import('@/pages/admin/UsersPage.vue'),
        meta: { title: 'nav.users', admin: true },
      },
      {
        path: 'admin/spaces',
        name: 'admin-spaces',
        component: () => import('@/pages/admin/SpacesPage.vue'),
        meta: { title: 'access.spaces.title', admin: true },
      },
      {
        path: 'admin/sso',
        name: 'admin-sso',
        component: () => import('@/pages/admin/SSOPage.vue'),
        meta: { title: 'sso.title', admin: true },
      },
      {
        path: 'admin/guests',
        name: 'admin-guests',
        component: () => import('@/pages/admin/GuestsPage.vue'),
        meta: { title: 'access.guests.title', admin: true },
      },
      {
        path: 'admin/audit',
        name: 'admin-audit',
        component: () => import('@/pages/admin/AuditPage.vue'),
        meta: { title: 'access.audit.title', admin: true },
      },
      {
        path: 'shares',
        name: 'shares',
        component: () => import('@/pages/SharesPage.vue'),
        meta: { title: 'access.shares.title' },
      },
      {
        path: 'admin/ai',
        name: 'admin-ai',
        component: () => import('@/pages/admin/AIPage.vue'),
        meta: { title: 'nav.ai', admin: true },
      },
      {
        path: 'admin/jobs',
        name: 'jobs',
        component: () => import('@/pages/JobsPage.vue'),
        meta: { title: 'nav.jobs', admin: true },
      },
      {
        path: 'admin/system',
        name: 'system',
        component: () => import('@/pages/admin/SystemPage.vue'),
        meta: { title: 'nav.system', admin: true },
      },
      {
        path: 'admin/logs',
        name: 'admin-logs',
        component: () => import('@/pages/admin/LogsPage.vue'),
        meta: { title: 'nav.logs', admin: true },
      },
      {
        path: 'admin/data',
        name: 'admin-data',
        component: () => import('@/pages/admin/DataPage.vue'),
        meta: { title: 'nav.importExport', admin: true },
      },
      { path: 'trash', name: 'trash', component: () => import('@/pages/TrashPage.vue'), meta: { title: 'nav.trash' } },
      {
        path: 'automations',
        name: 'automations',
        component: () => import('@/pages/AutomationsPage.vue'),
        meta: { title: 'nav.automations' },
      },
      {
        path: 'automations/new',
        name: 'automation-new',
        component: () => import('@/pages/AutomationEditPage.vue'),
        meta: { title: 'automations.new' },
      },
      {
        path: 'automations/destinations',
        name: 'destinations',
        component: () => import('@/pages/DestinationsPage.vue'),
        meta: { title: 'automations.destinationsTitle' },
      },
      {
        path: 'automations/:id',
        name: 'automation',
        component: () => import('@/pages/AutomationEditPage.vue'),
        meta: { title: 'automations.edit' },
      },
      {
        path: 'settings',
        name: 'settings',
        component: () => import('@/pages/SettingsPage.vue'),
        meta: { title: 'nav.settings' },
      },
      {
        path: 'sources',
        name: 'sources',
        component: () => import('@/pages/SourcesPage.vue'),
        meta: { title: 'nav.sources' },
      },
      {
        path: 'api-tokens',
        name: 'api-tokens',
        component: () => import('@/pages/ApiTokensPage.vue'),
        meta: { title: 'nav.apiTokens' },
      },
      { path: 'settings/ai', redirect: { name: 'admin-ai' } },
      { path: 'settings/tokens', redirect: { name: 'api-tokens' } },
      { path: 'settings/api-tokens', redirect: { name: 'api-tokens' } },
      { path: 'settings/sources', redirect: (to) => ({ name: 'sources', query: to.query, hash: to.hash }) },
      { path: 'share', name: 'share', component: () => import('@/pages/SharePage.vue'), meta: { title: 'share.title' } },
      { path: 'ask', name: 'ask', component: () => import('@/pages/AskPage.vue'), meta: { title: 'nav.ask' } },
      {
        path: ':pathMatch(.*)*',
        name: 'not-found',
        component: () => import('@/pages/NotFoundPage.vue'),
        meta: { title: 'notFound.title' },
      },
    ],
  },
  {
    path: '/u/:token',
    name: 'upload-link',
    component: () => import('@/pages/UploadLinkPage.vue'),
    meta: { public: true, title: 'sources.public.title' },
  },
  {
    path: '/s/:token',
    name: 'public-share',
    component: () => import('@/pages/PublicSharePage.vue'),
    meta: { public: true, title: 'access.public.title' },
  },
  {
    path: '/g/:token',
    name: 'guest-login',
    component: () => import('@/pages/GuestLoginPage.vue'),
    meta: { public: true, title: 'access.guestLogin.title' },
  },
  {
    path: '/login',
    name: 'login',
    component: () => import('@/pages/LoginPage.vue'),
    meta: { public: true, title: 'auth.signIn' },
  },
  {
    path: '/setup',
    name: 'setup',
    component: () => import('@/pages/SetupPage.vue'),
    meta: { public: true, title: 'setup.welcomeTitle' },
  },
]

export const router = createRouter({
  history: createWebHistory(`${BASE_PATH}/`),
  routes,
  scrollBehavior(to, _from, saved) {
    if (saved) return saved
    if (to.hash) return { el: to.hash }
    return { top: 0 }
  },
})

router.beforeEach(async (to) => {
  let needsSetup = false
  try {
    const status = await queryClient.fetchQuery({ queryKey: qk.setupStatus, queryFn: api.setup.status, staleTime: Infinity })
    needsSetup = status.needsSetup
  } catch {
    // server unreachable: fall through and let pages show errors
  }
  if (needsSetup) return to.name === 'setup' ? true : { name: 'setup' }
  if (to.name === 'setup') return { name: 'home' }

  if (to.meta.public) return true
  try {
    const me = await queryClient.fetchQuery({ queryKey: qk.me, queryFn: api.auth.me, staleTime: 5 * 60_000 })
    setActiveSpaceFilter(me.activeSpaceId)
    if (to.matched.some((r) => r.meta.admin) && me.role !== 'admin') return { name: 'home' }
    return true
  } catch (err) {
    if (err instanceof ApiError && err.isUnauthorized) {
      return { name: 'login', query: to.fullPath !== '/' ? { redirect: to.fullPath } : {} }
    }
    return true
  }
})
