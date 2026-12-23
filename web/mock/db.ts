import { createHash } from 'node:crypto'
import type {
  Correspondent,
  Document,
  DocumentType,
  Folder,
  Settings,
  Tag,
  User,
} from '../src/api/types'
import { generateContent, type Kind } from './content'
import { int, mulberry32, type Rng } from './rand'

export const TODAY = '2026-12-11'
export const VERSION = '0.1.0-mock'

export const PALETTE = [
  '#64748b', '#ef4444', '#f97316', '#eab308', '#22c55e',
  '#14b8a6', '#3b82f6', '#6366f1', '#a855f7', '#ec4899',
] as const

export interface DocRecord extends Document {
  kind: Kind
  content: string
  deletedAt: string | null
  /** Real uploaded bytes (only for uploads). */
  bytes: Uint8Array | null
}

export type FolderRecord = Omit<Folder, 'path' | 'documentCount'>
export type TagRecord = Omit<Tag, 'documentCount'>
export type NamedRecord = Omit<Correspondent, 'documentCount'>

export interface Job {
  jobId: string
  documentId: string
  filename: string
  stage: string
}

export interface Db {
  needsSetup: boolean
  users: User[]
  session: User | null
  docs: DocRecord[]
  folders: FolderRecord[]
  tags: TagRecord[]
  correspondents: NamedRecord[]
  documentTypes: NamedRecord[]
  settings: Settings
  jobs: Map<string, Job>
  seq: { doc: number; asn: number; id: number }
}

export const DEMO_USER: User = {
  id: 'usr_demo',
  username: 'demo',
  displayName: 'Alex Morgan',
  email: 'alex@example.com',
  role: 'admin',
  familyRole: 'owner',
  createdAt: '2024-01-06T10:12:00.000Z',
}

const FOLDERS: [id: string, name: string, parent: string | null][] = [
  ['fld_finance', 'Finance', null],
  ['fld_banking', 'Banking', 'fld_finance'],
  ['fld_taxes', 'Taxes', 'fld_finance'],
  ['fld_taxes_2025', '2025', 'fld_taxes'],
  ['fld_taxes_2026', '2026', 'fld_taxes'],
  ['fld_receipts', 'Receipts', 'fld_finance'],
  ['fld_home', 'Home', null],
  ['fld_mortgage', 'Mortgage', 'fld_home'],
  ['fld_utilities', 'Utilities', 'fld_home'],
  ['fld_insurance', 'Insurance', 'fld_home'],
  ['fld_health', 'Health', null],
  ['fld_car', 'Car', null],
  ['fld_work', 'Work', null],
  ['fld_payslips', 'Payslips', 'fld_work'],
  ['fld_family', 'Family', null],
  ['fld_school', 'School', 'fld_family'],
]

const TAGS: [id: string, name: string, color: string][] = [
  ['tag_tax', 'Tax', '#ef4444'],
  ['tag_important', 'Important', '#f97316'],
  ['tag_receipt', 'Receipt', '#64748b'],
  ['tag_warranty', 'Warranty', '#14b8a6'],
  ['tag_insurance', 'Insurance', '#3b82f6'],
  ['tag_medical', 'Medical', '#ec4899'],
  ['tag_utilities', 'Utilities', '#eab308'],
  ['tag_to_pay', 'To pay', '#ef4444'],
  ['tag_paid', 'Paid', '#22c55e'],
  ['tag_kids', 'Kids', '#a855f7'],
  ['tag_car', 'Car', '#6366f1'],
  ['tag_subscription', 'Subscription', '#14b8a6'],
]

const CORRESPONDENTS: [string, string][] = [
  ['cor_northwind', 'Northwind Bank'],
  ['cor_citywater', 'City Water & Power'],
  ['cor_acme', 'Acme Insurance'],
  ['cor_irs', 'IRS'],
  ['cor_patel', 'Dr. Patel Family Clinic'],
  ['cor_contoso', 'Contoso Ltd'],
  ['cor_fabrikam', 'Fabrikam Motors'],
  ['cor_greenleaf', 'Greenleaf Elementary'],
  ['cor_comcast', 'Comcast'],
  ['cor_amazon', 'Amazon'],
  ['cor_ikea', 'IKEA'],
  ['cor_homedepot', 'Home Depot'],
  ['cor_statefarm', 'State Farm'],
  ['cor_verizon', 'Verizon'],
  ['cor_riverside', 'Riverside Dental'],
  ['cor_evergreen', 'Evergreen Home Loans'],
]

const DOC_TYPES: [string, string][] = [
  ['dt_invoice', 'Invoice'],
  ['dt_receipt', 'Receipt'],
  ['dt_bank_statement', 'Bank statement'],
  ['dt_payslip', 'Payslip'],
  ['dt_tax_form', 'Tax form'],
  ['dt_insurance_policy', 'Insurance policy'],
  ['dt_letter', 'Letter'],
  ['dt_contract', 'Contract'],
  ['dt_medical_record', 'Medical record'],
  ['dt_warranty', 'Warranty'],
]

interface Spec {
  kind: Kind
  title: string
  filename: string
  cor: string | null
  type: string | null
  folder: string | null
  tags: string[]
  date: string
  mime?: string
  notes?: string
  status?: Document['status']
  error?: string
  trashed?: boolean
  inbox?: boolean
}

const MONTH_NAMES = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']

function lastDay(y: number, m: number): string {
  const d = new Date(Date.UTC(y, m, 0)).getUTCDate()
  return `${y}-${String(m).padStart(2, '0')}-${d}`
}

function seedSpecs(): Spec[] {
  const s: Spec[] = []
  // Monthly bank statements 2025-11 .. 2026-11
  for (let i = 0; i < 13; i++) {
    const y = 2025 + Math.floor((10 + i) / 12)
    const m = ((10 + i) % 12) + 1
    const mm = String(m).padStart(2, '0')
    s.push({
      kind: 'bank', title: `Northwind checking statement ${MONTH_NAMES[m - 1]} ${y}`, filename: `statement_${y}-${mm}.pdf`,
      cor: 'cor_northwind', type: 'dt_bank_statement', folder: 'fld_banking', tags: [], date: lastDay(y, m),
    })
  }
  // Utility bills every other month
  for (let i = 0; i < 8; i++) {
    const y = 2025 + Math.floor((2 + i * 2) / 12)
    const m = ((2 + i * 2) % 12) + 1
    const mm = String(m).padStart(2, '0')
    const latest = i === 7
    s.push({
      kind: 'utility', title: `Electricity & water bill ${MONTH_NAMES[m - 1]} ${y}`, filename: `CWP_bill_${y}${mm}.pdf`,
      cor: 'cor_citywater', type: 'dt_invoice', folder: 'fld_utilities',
      tags: ['tag_utilities', latest ? 'tag_to_pay' : 'tag_paid'], date: `${y}-${mm}-0${(i % 5) + 3}`,
    })
  }
  for (const [d, n] of [['2026-07-18', 'Jul'], ['2026-09-18', 'Sep'], ['2026-11-18', 'Nov']] as const) {
    s.push({
      kind: 'invoice', title: `Xfinity internet bill ${n} 2026`, filename: `xfinity_${d.replace(/-/g, '')}.pdf`,
      cor: 'cor_comcast', type: 'dt_invoice', folder: 'fld_utilities', tags: ['tag_subscription', 'tag_utilities', 'tag_paid'], date: d,
    })
  }
  for (const [d, n] of [['2026-08-22', 'August'], ['2026-10-22', 'October'], ['2026-11-22', 'November']] as const) {
    s.push({
      kind: 'invoice', title: `Verizon wireless bill ${n} 2026`, filename: `MyBill_${d.slice(5, 7)}.${d.slice(8)}.${d.slice(0, 4)}.pdf`,
      cor: 'cor_verizon', type: 'dt_invoice', folder: 'fld_utilities', tags: ['tag_subscription'], date: d,
    })
  }
  // Payslips 2026-01 .. 2026-11
  for (let m = 1; m <= 11; m++) {
    const mm = String(m).padStart(2, '0')
    s.push({
      kind: 'payslip', title: `Payslip ${MONTH_NAMES[m - 1]} 2026`, filename: `payslip_2026_${mm}.pdf`,
      cor: 'cor_contoso', type: 'dt_payslip', folder: 'fld_payslips', tags: [], date: lastDay(2026, m),
    })
  }
  // Tax
  s.push(
    { kind: 'tax', title: 'W-2 Wage and Tax Statement 2024', filename: 'W2_2024_Contoso.pdf', cor: 'cor_contoso', type: 'dt_tax_form', folder: 'fld_taxes', tags: ['tag_tax', 'tag_important'], date: '2025-01-28' },
    { kind: 'tax', title: 'Form 1040 tax return 2024', filename: '2024_Form_1040_signed.pdf', cor: 'cor_irs', type: 'dt_tax_form', folder: 'fld_taxes', tags: ['tag_tax', 'tag_important'], date: '2025-04-09', notes: 'Filed electronically April 9. Refund of $1,241.32 received April 30.' },
    { kind: 'tax', title: 'W-2 Wage and Tax Statement 2025', filename: 'W2_2025_Contoso.pdf', cor: 'cor_contoso', type: 'dt_tax_form', folder: 'fld_taxes_2025', tags: ['tag_tax', 'tag_important'], date: '2026-01-27' },
    { kind: 'tax', title: '1099-INT interest income 2025', filename: '1099-INT_2025_northwind.pdf', cor: 'cor_northwind', type: 'dt_tax_form', folder: 'fld_taxes_2025', tags: ['tag_tax'], date: '2026-01-31' },
    { kind: 'tax', title: 'Form 1098 mortgage interest 2025', filename: 'Form1098_2025.pdf', cor: 'cor_evergreen', type: 'dt_tax_form', folder: 'fld_taxes_2025', tags: ['tag_tax'], date: '2026-01-30' },
    { kind: 'tax', title: 'IRS notice CP12 adjustment 2025', filename: 'IRS_CP12_notice.pdf', cor: 'cor_irs', type: 'dt_letter', folder: 'fld_taxes_2025', tags: ['tag_tax', 'tag_important'], date: '2026-05-19', notes: 'Small adjustment on estimated payments. Agree with it, nothing to do.' },
    { kind: 'tax', title: 'Estimated tax payment Q3 2026', filename: '1040-ES_Q3_2026_confirmation.pdf', cor: 'cor_irs', type: 'dt_tax_form', folder: 'fld_taxes_2026', tags: ['tag_tax', 'tag_paid'], date: '2026-09-15' },
  )
  // Insurance
  s.push(
    { kind: 'insurance', title: 'Homeowners policy declarations 2026', filename: 'Acme_HO3_declarations_2026.pdf', cor: 'cor_acme', type: 'dt_insurance_policy', folder: 'fld_insurance', tags: ['tag_insurance', 'tag_important'], date: '2026-03-01' },
    { kind: 'letter', title: 'Homeowners policy renewal notice', filename: 'acme_renewal_notice.pdf', cor: 'cor_acme', type: 'dt_letter', folder: 'fld_insurance', tags: ['tag_insurance'], date: '2026-01-29' },
    { kind: 'insurance', title: 'Auto policy declarations 2026', filename: 'StateFarm_auto_dec_page.pdf', cor: 'cor_statefarm', type: 'dt_insurance_policy', folder: 'fld_car', tags: ['tag_insurance', 'tag_car', 'tag_important'], date: '2026-06-12' },
    { kind: 'insurance', title: 'Auto policy declarations 2025', filename: 'StateFarm_auto_dec_page_2025.pdf', cor: 'cor_statefarm', type: 'dt_insurance_policy', folder: 'fld_car', tags: ['tag_insurance', 'tag_car'], date: '2025-06-12' },
  )
  // Mortgage
  s.push(
    { kind: 'contract', title: 'Mortgage closing agreement', filename: 'Closing_Package_1428_Elm.pdf', cor: 'cor_evergreen', type: 'dt_contract', folder: 'fld_mortgage', tags: ['tag_important'], date: '2024-06-14', notes: 'Original is in the fire safe. 30-year fixed at 3.625%.' },
    { kind: 'mortgage', title: 'Mortgage statement October 2026', filename: 'evergreen_stmt_2026-10.pdf', cor: 'cor_evergreen', type: 'dt_bank_statement', folder: 'fld_mortgage', tags: ['tag_paid'], date: '2026-10-16' },
    { kind: 'mortgage', title: 'Mortgage statement November 2026', filename: 'evergreen_stmt_2026-11.pdf', cor: 'cor_evergreen', type: 'dt_bank_statement', folder: 'fld_mortgage', tags: ['tag_to_pay'], date: '2026-11-16' },
  )
  // Health
  s.push(
    { kind: 'medical', title: 'Annual physical visit summary', filename: 'visit_summary_2026-02-11.pdf', cor: 'cor_patel', type: 'dt_medical_record', folder: 'fld_health', tags: ['tag_medical'], date: '2026-02-11' },
    { kind: 'medical', title: 'Blood test lab results', filename: 'lab_results_lipid_panel.pdf', cor: 'cor_patel', type: 'dt_medical_record', folder: 'fld_health', tags: ['tag_medical', 'tag_important'], date: '2026-02-18' },
    { kind: 'invoice', title: 'Dental cleaning invoice', filename: 'Riverside_Dental_INV_2026-04.pdf', cor: 'cor_riverside', type: 'dt_invoice', folder: 'fld_health', tags: ['tag_medical', 'tag_paid'], date: '2026-04-07' },
    { kind: 'invoice', title: 'Dental filling invoice', filename: 'Riverside_Dental_INV_2026-10.pdf', cor: 'cor_riverside', type: 'dt_invoice', folder: 'fld_health', tags: ['tag_medical', 'tag_to_pay'], date: '2026-10-21' },
    { kind: 'medical', title: 'Kids checkup visit summary', filename: 'IMG_5017.jpg', mime: 'image/jpeg', cor: 'cor_patel', type: 'dt_medical_record', folder: 'fld_health', tags: ['tag_medical', 'tag_kids'], date: '2025-09-03' },
  )
  // Car
  s.push(
    { kind: 'contract', title: 'Vehicle purchase agreement Aurora LX', filename: 'Fabrikam_purchase_agreement.pdf', cor: 'cor_fabrikam', type: 'dt_contract', folder: 'fld_car', tags: ['tag_car', 'tag_important'], date: '2024-03-22' },
    { kind: 'warranty', title: 'Aurora LX powertrain warranty', filename: 'powertrain_warranty.pdf', cor: 'cor_fabrikam', type: 'dt_warranty', folder: 'fld_car', tags: ['tag_car', 'tag_warranty'], date: '2024-03-22' },
    { kind: 'invoice', title: '30,000 mile service invoice', filename: 'RO_448812.pdf', cor: 'cor_fabrikam', type: 'dt_invoice', folder: 'fld_car', tags: ['tag_car', 'tag_paid'], date: '2025-05-10' },
    { kind: 'invoice', title: 'Brake service invoice', filename: 'RO_471209.pdf', cor: 'cor_fabrikam', type: 'dt_invoice', folder: 'fld_car', tags: ['tag_car', 'tag_paid'], date: '2026-03-28' },
    { kind: 'invoice', title: 'Oil change and tire rotation', filename: 'RO_493377.pdf', cor: 'cor_fabrikam', type: 'dt_invoice', folder: 'fld_car', tags: ['tag_car', 'tag_to_pay'], date: '2026-11-30' },
  )
  // School
  s.push(
    { kind: 'letter', title: 'Field trip permission slip', filename: 'field_trip_permission.pdf', cor: 'cor_greenleaf', type: 'dt_letter', folder: 'fld_school', tags: ['tag_kids'], date: '2026-10-02', notes: 'Signed and returned Oct 5.' },
    { kind: 'letter', title: 'Picture day information', filename: 'picture_day.pdf', cor: 'cor_greenleaf', type: 'dt_letter', folder: 'fld_school', tags: ['tag_kids'], date: '2026-09-08' },
    { kind: 'letter', title: 'Winter concert schedule', filename: 'IMG_5388.jpg', mime: 'image/jpeg', cor: 'cor_greenleaf', type: 'dt_letter', folder: 'fld_school', tags: ['tag_kids'], date: '2026-12-02' },
  )
  // Receipts
  s.push(
    { kind: 'receipt', title: 'IKEA bookshelf receipt', filename: 'IMG_4821.jpg', mime: 'image/jpeg', cor: 'cor_ikea', type: 'dt_receipt', folder: 'fld_receipts', tags: ['tag_receipt'], date: '2025-08-16' },
    { kind: 'receipt', title: 'Home Depot paint supplies', filename: 'IMG_5102.jpg', mime: 'image/jpeg', cor: 'cor_homedepot', type: 'dt_receipt', folder: 'fld_receipts', tags: ['tag_receipt'], date: '2026-04-25' },
    { kind: 'receipt', title: 'Home Depot doorbell receipt', filename: 'IMG_5291.jpg', mime: 'image/jpeg', cor: 'cor_homedepot', type: 'dt_receipt', folder: 'fld_receipts', tags: ['tag_receipt', 'tag_warranty'], date: '2026-07-04' },
    { kind: 'invoice', title: 'Amazon order 113-4829175', filename: 'Amazon_order_113-4829175.pdf', cor: 'cor_amazon', type: 'dt_invoice', folder: 'fld_receipts', tags: ['tag_receipt', 'tag_paid'], date: '2026-08-29' },
    { kind: 'invoice', title: 'Amazon order 114-0071623', filename: 'Amazon_order_114-0071623.pdf', cor: 'cor_amazon', type: 'dt_invoice', folder: 'fld_receipts', tags: ['tag_receipt', 'tag_paid'], date: '2026-11-28' },
    { kind: 'warranty', title: 'IKEA kitchen warranty', filename: 'IKEA_kitchen_warranty.pdf', cor: 'cor_ikea', type: 'dt_warranty', folder: 'fld_receipts', tags: ['tag_warranty'], date: '2025-08-16' },
  )
  // Misc
  s.push(
    { kind: 'contract', title: 'Employment agreement', filename: 'Contoso_offer_letter_signed.docx', mime: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', cor: 'cor_contoso', type: 'dt_contract', folder: 'fld_work', tags: ['tag_important'], date: '2024-01-15' },
    { kind: 'note', title: 'House notes and emergency contacts', filename: 'house-notes.txt', mime: 'text/plain', cor: null, type: null, folder: 'fld_home', tags: [], date: '2025-11-02' },
    { kind: 'letter', title: 'Comcast rate change notice', filename: 'comcast_rate_change.pdf', cor: 'cor_comcast', type: 'dt_letter', folder: 'fld_utilities', tags: ['tag_subscription'], date: '2026-02-14', trashed: true },
    { kind: 'bank', title: 'Northwind checking statement September 2026 (copy)', filename: 'statement_2026-09 (1).pdf', cor: 'cor_northwind', type: 'dt_bank_statement', folder: 'fld_banking', tags: [], date: '2026-09-30', trashed: true },
  )
  // Inbox items: recent, mostly untriaged
  s.push(
    { kind: 'letter', title: 'Scan 2026-12-11 09.14', filename: 'scan_2026-12-11_0914.pdf', cor: null, type: null, folder: null, tags: [], date: TODAY, status: 'processing' },
    { kind: 'photo', title: 'IMG 5530', filename: 'IMG_5530.HEIC', mime: 'image/heic', cor: null, type: null, folder: null, tags: [], date: '2026-12-10', status: 'failed', error: 'Unsupported image format: HEIC decoding failed (libheif not available)' },
    { kind: 'receipt', title: 'IKEA receipt', filename: 'IMG_5517.jpg', mime: 'image/jpeg', cor: 'cor_ikea', type: 'dt_receipt', folder: null, tags: ['tag_receipt'], date: '2026-12-06' },
    { kind: 'letter', title: 'Acme Insurance premium change', filename: 'scan_2026-12-08_1802.pdf', cor: 'cor_acme', type: 'dt_letter', folder: null, tags: [], date: '2026-12-08' },
    { kind: 'photo', title: 'Whiteboard photo', filename: 'IMG_5502.png', mime: 'image/png', cor: null, type: null, folder: null, tags: [], date: '2026-12-03' },
  )
  return s
}

/** Number of most recent docs (by createdAt) that are left unfiled as the inbox. */
const INBOX_SIZE = 15

function isoAt(date: string, rng: Rng, minDays: number, maxDays: number): string {
  const t = new Date(`${date}T00:00:00Z`)
  t.setUTCDate(t.getUTCDate() + int(rng, minDays, maxDays))
  t.setUTCHours(int(rng, 7, 21), int(rng, 0, 59), int(rng, 0, 59))
  const cap = new Date(`${TODAY}T17:30:00Z`)
  return (t > cap ? new Date(cap.getTime() - int(rng, 1, 600) * 60_000) : t).toISOString()
}

function sha256(s: string): string {
  return createHash('sha256').update(s).digest('hex')
}

function buildDocs(names: Map<string, string>): DocRecord[] {
  const rng = mulberry32(20261211)
  const specs = seedSpecs()
  const docs = specs.map((spec, i): DocRecord => {
    const mime = spec.mime ?? 'application/pdf'
    const image = mime.startsWith('image/')
    const createdAt = spec.date === TODAY ? `${TODAY}T17:14:00.000Z` : isoAt(spec.date, rng, 0, 6)
    const status = spec.status ?? 'ready'
    const size = image ? int(rng, 900_000, 4_100_000) : mime === 'text/plain' ? int(rng, 2_000, 9_000) : int(rng, 40_000, 1_800_000)
    const id = `doc_${String(i + 1).padStart(3, '0')}`
    return {
      id,
      title: spec.title,
      originalFilename: spec.filename,
      mimeType: mime,
      size,
      pageCount: status === 'ready' ? (image ? 1 : spec.kind === 'bank' || spec.kind === 'contract' ? int(rng, 2, 4) : int(rng, 1, 2)) : null,
      checksum: sha256(`${id}:${spec.filename}`),
      status,
      error: spec.error ?? null,
      folderId: spec.folder,
      correspondentId: spec.cor,
      documentTypeId: spec.type,
      tagIds: spec.tags,
      asn: null,
      documentDate: status === 'ready' ? spec.date : null,
      createdAt,
      updatedAt: createdAt,
      hasArchive: status === 'ready' && (mime === 'application/pdf' || image),
      notes: spec.notes ?? '',
      kind: spec.kind,
      content: status === 'ready'
        ? generateContent({ id, kind: spec.kind, title: spec.title, correspondent: spec.cor ? names.get(spec.cor) ?? null : null, date: spec.date })
        : '',
      deletedAt: spec.trashed ? isoAt(TODAY, rng, -9, -1) : null,
      bytes: null,
    }
  })

  const byCreated = [...docs].sort((a, b) => a.createdAt.localeCompare(b.createdAt))
  byCreated
    .filter((d) => !d.deletedAt)
    .slice(-INBOX_SIZE)
    .forEach((d) => {
      d.folderId = null
    })
  let asn = 0
  for (const d of byCreated) {
    if (d.folderId !== null && d.status === 'ready' && rng() < 0.6) d.asn = ++asn
  }
  for (const title of ['Annual physical visit summary', 'Blood test lab results']) {
    const d = docs.find((x) => x.title === title)
    if (d) {
      d.sensitivity = 'sensitive'
      d.ownerId = DEMO_USER.id
      d.excludeFromAi = true
    }
  }
  const secret = docs.find((x) => x.title === 'W-2 Wage and Tax Statement 2025')
  if (secret) {
    secret.sensitivity = 'secret'
    secret.ownerId = DEMO_USER.id
    secret.excludeFromAi = true
  }
  return docs
}

export function createDb(opts: { needsSetup?: boolean } = {}): Db {
  const correspondents = CORRESPONDENTS.map(([id, name]) => ({ id, name }))
  const names = new Map(correspondents.map((c) => [c.id, c.name]))
  const docs = buildDocs(names)
  const demo = { ...DEMO_USER }
  return {
    needsSetup: !!opts.needsSetup,
    users: opts.needsSetup ? [] : [demo],
    session: opts.needsSetup ? null : demo,
    docs,
    folders: FOLDERS.map(([id, name, parentId], i) => ({
      id,
      name,
      parentId,
      createdAt: new Date(Date.UTC(2024, 0, 6, 10, 20 + i)).toISOString(),
    })),
    tags: TAGS.map(([id, name, color]) => ({ id, name, color, parentId: null })),
    correspondents,
    documentTypes: DOC_TYPES.map(([id, name]) => ({ id, name })),
    settings: { ocrLanguages: ['eng'], lowResourceMode: false, trashRetentionDays: 30 },
    jobs: new Map(),
    seq: { doc: docs.length, asn: Math.max(0, ...docs.map((d) => d.asn ?? 0)), id: 0 },
  }
}

export let db: Db = createDb()

/** Feature modules register here so resetDb clears their session state too. */
export const onResetDb: Array<() => void> = []

export function resetDb(opts: { needsSetup?: boolean } = {}): Db {
  db = createDb(opts)
  for (const fn of onResetDb) fn()
  return db
}

type DocumentEnricher = (record: DocRecord, doc: Document) => Document
let enrichDocument: DocumentEnricher | null = null

/** Lets the organize mock add review, field, and relation data without an import cycle. */
export function onDocument(fn: DocumentEnricher) {
  enrichDocument = fn
}

/** Effective Exclude from AI. Sensitive documents start excluded until the document switch is turned off. */
export function excludedFromAi(d: DocRecord): boolean {
  return !!d.excludeFromAi
}

export function toDocument(d: DocRecord): Document {
  const { kind: _kind, content: _content, deletedAt: _deletedAt, bytes: _bytes, ...doc } = d
  const base = { ...doc, tagIds: [...doc.tagIds], excludeFromAi: excludedFromAi(d) }
  return enrichDocument ? enrichDocument(d, base) : base
}

export function liveDocs(): DocRecord[] {
  return db.docs.filter((d) => !d.deletedAt)
}

export function folderPath(id: string): string {
  const parts: string[] = []
  let cur = db.folders.find((f) => f.id === id)
  const seen = new Set<string>()
  while (cur && !seen.has(cur.id)) {
    seen.add(cur.id)
    parts.unshift(cur.name)
    const parentId: string | null = cur.parentId
    cur = parentId ? db.folders.find((f) => f.id === parentId) : undefined
  }
  return `/${parts.join('/')}`
}

export function folderSubtree(id: string): Set<string> {
  const out = new Set<string>([id])
  let grew = true
  while (grew) {
    grew = false
    for (const f of db.folders) {
      if (f.parentId && out.has(f.parentId) && !out.has(f.id)) {
        out.add(f.id)
        grew = true
      }
    }
  }
  return out
}

export function toFolder(f: FolderRecord): Folder {
  const live = liveDocs()
  return { ...f, path: folderPath(f.id), documentCount: live.filter((d) => d.folderId === f.id).length }
}

export function toTag(t: TagRecord): Tag {
  return { ...t, documentCount: liveDocs().filter((d) => d.tagIds.includes(t.id)).length }
}

export function toCorrespondent(c: NamedRecord): Correspondent {
  return { ...c, documentCount: liveDocs().filter((d) => d.correspondentId === c.id).length }
}

export function toDocumentType(c: NamedRecord): DocumentType {
  return { ...c, documentCount: liveDocs().filter((d) => d.documentTypeId === c.id).length }
}

export function correspondentName(id: string | null): string | null {
  return id ? db.correspondents.find((c) => c.id === id)?.name ?? null : null
}

export function slugId(prefix: string, name: string, taken: (id: string) => boolean): string {
  const base = `${prefix}_${name.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_|_$/g, '') || 'item'}`
  let id = base
  for (let n = 2; taken(id); n++) id = `${base}_${n}`
  return id
}
