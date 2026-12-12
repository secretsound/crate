import { int, pick, pickSome, rngFor, type Rng } from './rand'

export type Kind =
  | 'bank'
  | 'utility'
  | 'invoice'
  | 'receipt'
  | 'payslip'
  | 'tax'
  | 'insurance'
  | 'letter'
  | 'medical'
  | 'contract'
  | 'warranty'
  | 'mortgage'
  | 'note'
  | 'photo'

export interface ContentInput {
  id: string
  kind: Kind
  title: string
  correspondent: string | null
  date: string | null
}

const MONTHS = [
  'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
]

export function longDate(iso: string): string {
  const [y, m, d] = iso.split('-').map(Number)
  return `${MONTHS[(m ?? 1) - 1]} ${d ?? 1}, ${y}`
}

function shortDate(iso: string): string {
  const [, m, d] = iso.split('-')
  return `${m}/${d}`
}

function addDays(iso: string, days: number): string {
  const t = new Date(`${iso}T12:00:00Z`)
  t.setUTCDate(t.getUTCDate() + days)
  return t.toISOString().slice(0, 10)
}

function monthStart(iso: string): string {
  return `${iso.slice(0, 8)}01`
}

export function money(n: number): string {
  const neg = n < 0
  const [whole = '0', frac = '00'] = Math.abs(n).toFixed(2).split('.')
  const grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  return `${neg ? '-' : ''}$${grouped}.${frac}`
}

function row(label: string, value: string, width = 52): string {
  const pad = Math.max(2, width - label.length - value.length)
  return label + ' '.repeat(pad) + value
}

const ADDRESS = ['Alex Morgan', '1428 Elm Street', 'Springfield, OR 97477']

type Item = readonly [string, number]

const CATALOG: Record<string, readonly Item[]> = {
  Comcast: [
    ['Xfinity Internet 800 Mbps', 80],
    ['xFi Gateway equipment rental', 15],
    ['Xfinity Stream TV - Choice', 30],
    ['Broadcast TV fee', 24.95],
    ['Regional sports fee', 9.4],
  ],
  Verizon: [
    ['Unlimited Plus - line 1 (541) 555-0187', 45],
    ['Unlimited Plus - line 2 (541) 555-0164', 45],
    ['Device payment - iPhone 16 (18 of 36)', 22.22],
    ['Apple Music add-on', 10.99],
    ['Taxes, governmental surcharges and fees', 14.86],
  ],
  'Fabrikam Motors': [
    ['Full synthetic oil change 0W-20', 89.95],
    ['Tire rotation and balance', 49.5],
    ['Front brake pads and rotor resurfacing', 389.0],
    ['Cabin air filter replacement', 54.0],
    ['Engine air filter', 42.75],
    ['Multi-point inspection', 0],
    ['Wiper blades (pair)', 38.9],
    ['Labor - diagnostic 1.0 h', 145.0],
  ],
  'Riverside Dental': [
    ['Periodic oral evaluation (D0120)', 68],
    ['Prophylaxis - adult (D1110)', 112],
    ['Bitewing x-rays, four films (D0274)', 74],
    ['Fluoride varnish (D1206)', 42],
    ['Composite filling, one surface (D2391)', 185],
  ],
  Amazon: [
    ['Anker 65W USB-C charger', 35.99],
    ['Bounty paper towels, 12 rolls', 28.49],
    ['Brother TN-760 toner cartridge', 72.99],
    ['HDMI 2.1 cable, 6 ft', 12.99],
    ['Kids illustrated atlas', 18.5],
    ['Philips Hue bulb 2-pack', 29.99],
    ['AA batteries, 24 count', 16.49],
  ],
  IKEA: [
    ['KALLAX shelf unit, white 77x147', 89.99],
    ['MALM 6-drawer dresser', 279.0],
    ['LACK side table, black-brown', 14.99],
    ['SKADIS pegboard', 39.99],
    ['TRADFRI LED bulb E26', 9.99],
    ['Swedish meatballs, frozen 2 lb', 11.99],
  ],
  'Home Depot': [
    ['BEHR Premium Plus eggshell 1 gal', 38.98],
    ['ScotchBlue painters tape 1.88 in', 8.97],
    ['DEWALT 20V drill bit set', 29.97],
    ['Mulch, brown 2 cu ft (x4)', 15.88],
    ['Ring video doorbell wired', 59.99],
    ['Toilet fill valve kit', 14.28],
  ],
}

const DEFAULT_ITEMS: readonly Item[] = [
  ['Professional services', 240],
  ['Materials and supplies', 86.4],
  ['Service call', 95],
]

function itemsFor(rng: Rng, correspondent: string | null, min: number, max: number): Item[] {
  const catalog = (correspondent && CATALOG[correspondent]) || DEFAULT_ITEMS
  return pickSome(rng, catalog, int(rng, min, Math.min(max, catalog.length)))
}

const TRANSACTIONS: readonly Item[] = [
  ['Evergreen Mortgage autopay', -1842.17],
  ['City Water & Power', -176.4],
  ['Comcast Xfinity', -134.95],
  ['Verizon Wireless', -138.07],
  ['Amazon Marketplace', -63.48],
  ["Trader Joe's #142", -118.32],
  ['Shell Oil 57441', -52.1],
  ['Netflix.com', -22.99],
  ['Transfer to savings ****7710', -500],
  ['ATM withdrawal - Main St', -80],
  ['Home Depot #4410', -96.71],
  ['Starbucks #11920', -6.45],
  ['State Farm auto premium', -127.5],
  ['Spotify USA', -11.99],
  ['Costco Wholesale #681', -212.66],
  ['Venmo cashout', 45],
  ['Interest paid', 3.12],
]

function bank(rng: Rng, input: ContentInput, date: string): string[] {
  const start = monthStart(date)
  const opening = int(rng, 2800, 7400) + int(rng, 0, 99) / 100
  const txs: { date: string; desc: string; amount: number }[] = [
    { date: addDays(start, 0), desc: 'Direct deposit - Contoso Ltd payroll', amount: 2915.06 },
    { date: addDays(start, 14), desc: 'Direct deposit - Contoso Ltd payroll', amount: 2915.06 },
  ]
  for (const [desc, base] of pickSome(rng, TRANSACTIONS, int(rng, 9, 13))) {
    const amount = Math.round(base * (0.85 + rng() * 0.3) * 100) / 100
    txs.push({ date: addDays(start, int(rng, 1, 27)), desc, amount })
  }
  txs.sort((a, b) => a.date.localeCompare(b.date))
  let balance = opening
  const credits = txs.filter((t) => t.amount > 0).reduce((s, t) => s + t.amount, 0)
  const debits = txs.filter((t) => t.amount < 0).reduce((s, t) => s + t.amount, 0)
  const lines = [
    (input.correspondent ?? 'Northwind Bank').toUpperCase(),
    'Statement of Account',
    '',
    ...ADDRESS,
    '',
    'Account: Everyday Checking ****4821',
    `Statement period: ${longDate(start)} - ${longDate(date)}`,
    '',
    'Account summary',
    row('Opening balance', money(opening)),
    row('Deposits and credits', money(credits)),
    row('Withdrawals and debits', money(debits)),
    row('Closing balance', money(opening + credits + debits)),
    '',
    'Transactions',
    'Date    Description                                   Amount     Balance',
  ]
  for (const t of txs) {
    balance += t.amount
    lines.push(`${shortDate(t.date)}   ${t.desc.padEnd(42)} ${money(t.amount).padStart(10)}  ${money(balance).padStart(10)}`)
  }
  lines.push(
    '',
    'Your Everyday Checking account earned 0.05% APY this period. Overdraft protection is linked to Savings ****7710.',
    'Questions about your statement? Call 1-800-555-0142, 24 hours a day, or visit northwindbank.example. Member FDIC. Equal Housing Lender.',
  )
  return lines
}

function utility(rng: Rng, input: ContentInput, date: string): string[] {
  const kwh = int(rng, 380, 980)
  const rate = 0.1342
  const gallons = int(rng, 2800, 6400)
  const energy = kwh * rate
  const delivery = 24.5
  const water = gallons * 0.0074
  const sewer = 28.4
  const fees = (energy + water) * 0.06
  const total = energy + delivery + water + sewer + fees
  const prev = int(rng, 30000, 48000)
  return [
    (input.correspondent ?? 'City Water & Power').toUpperCase(),
    'Customer service 1-800-555-0199  |  citywaterpower.example',
    '',
    ...ADDRESS,
    '',
    'Account number: 30-4471-882',
    `Bill date: ${longDate(date)}`,
    `Billing period: ${longDate(addDays(date, -60))} - ${longDate(addDays(date, -1))}`,
    `Payment due: ${longDate(addDays(date, 21))}`,
    '',
    'Electric service - Residential rate R-1',
    `Meter 88213-E   Previous read ${prev}   Current read ${prev + kwh}   Usage ${kwh} kWh`,
    row(`Energy charge ${kwh} kWh x $${rate}`, money(energy)),
    row('Delivery and basic charge', money(delivery)),
    'Water and sewer service',
    row(`Water usage ${gallons.toLocaleString('en-US')} gallons`, money(water)),
    row('Sewer service', money(sewer)),
    row('Taxes and franchise fees', money(fees)),
    '',
    row('Total amount due', money(total)),
    '',
    `Your average daily electric use was ${(kwh / 60).toFixed(1)} kWh, ${int(rng, 3, 14)}% ${rng() > 0.5 ? 'lower' : 'higher'} than the same period last year.`,
    'AutoPay is active on this account. The total amount due will be drafted from your bank account on the due date.',
    'Save energy this season: set your thermostat to 68F when you are home and lower it while you sleep.',
  ]
}

function invoice(rng: Rng, input: ContentInput, date: string): string[] {
  const cor = input.correspondent ?? 'Vendor'
  const items = itemsFor(rng, input.correspondent, 2, 5)
  const subtotal = items.reduce((s, [, p]) => s + p, 0)
  const taxed = cor !== 'Riverside Dental' && cor !== 'Comcast' && cor !== 'Verizon'
  const tax = taxed ? subtotal * 0.0825 : 0
  const number = `INV-${date.slice(0, 4)}-${int(rng, 10000, 99999)}`
  const lines = [
    cor.toUpperCase(),
    'INVOICE',
    '',
    'Bill to:',
    ...ADDRESS,
    '',
    `Invoice number: ${number}`,
    `Invoice date: ${longDate(date)}`,
    `Due date: ${longDate(addDays(date, 30))}`,
    cor === 'Fabrikam Motors' ? `Vehicle: 2021 Fabrikam Aurora LX  VIN 1FBX4K2R7MA0${int(rng, 10000, 99999)}  Odometer ${int(rng, 18000, 52000)} mi` : `Customer number: ${int(rng, 100000, 999999)}`,
    '',
    'Description                                        Qty      Amount',
  ]
  for (const [name, price] of items) lines.push(`${name.padEnd(48)}   1  ${money(price).padStart(10)}`)
  lines.push(
    '',
    row('Subtotal', money(subtotal), 66),
    row(taxed ? 'Sales tax 8.25%' : 'Taxes', money(tax), 66),
    row('Total due', money(subtotal + tax), 66),
    '',
    'Payment terms: net 30. Please include the invoice number with your payment.',
    `Thank you for choosing ${cor}. Questions about this invoice? Contact billing@${cor.toLowerCase().replace(/[^a-z]/g, '')}.example.`,
  )
  return lines
}

function receipt(rng: Rng, input: ContentInput, date: string): string[] {
  const cor = input.correspondent ?? 'Store'
  const items = itemsFor(rng, input.correspondent, 2, 6)
  const subtotal = items.reduce((s, [, p]) => s + p, 0)
  const tax = subtotal * 0.0825
  return [
    cor.toUpperCase(),
    `Store #${int(rng, 100, 4999)}  Springfield, OR`,
    `${longDate(date)}  ${int(rng, 9, 20)}:${String(int(rng, 0, 59)).padStart(2, '0')}`,
    '',
    ...items.map(([name, price]) => row(name.toUpperCase(), money(price), 44)),
    '',
    row('SUBTOTAL', money(subtotal), 44),
    row('TAX 8.25%', money(tax), 44),
    row('TOTAL', money(subtotal + tax), 44),
    '',
    'VISA ****4821  APPROVED',
    `AUTH ${int(rng, 100000, 999999)}  REF ${int(rng, 1000000, 9999999)}`,
    '',
    'Returns accepted within 90 days with receipt.',
    'Thank you for shopping with us!',
  ]
}

function payslip(rng: Rng, input: ContentInput, date: string): string[] {
  const month = Number(date.slice(5, 7))
  const gross = 7083.33
  const fed = 912.4
  const ss = gross * 0.062
  const medicare = gross * 0.0145
  const state = 498.7
  const k401 = gross * 0.06
  const health = 186.5
  const net = gross - fed - ss - medicare - state - k401 - health
  const ytd = (n: number) => money(n * month)
  const r = (label: string, cur: number) => `${label.padEnd(32)}${money(cur).padStart(12)}${ytd(cur).padStart(14)}`
  return [
    (input.correspondent ?? 'Contoso Ltd').toUpperCase(),
    'Earnings Statement',
    '',
    'Employee: Alex Morgan        Employee ID: C-10482',
    'Department: Product Engineering   Pay frequency: Monthly',
    `Pay period: ${longDate(monthStart(date))} - ${longDate(date)}`,
    `Pay date: ${longDate(date)}`,
    '',
    `${'Earnings'.padEnd(32)}${'Current'.padStart(12)}${'Year to date'.padStart(14)}`,
    r('Regular salary', gross),
    '',
    'Deductions',
    r('Federal income tax', fed),
    r('Social Security (6.2%)', ss),
    r('Medicare (1.45%)', medicare),
    r('Oregon state income tax', state),
    r('401(k) pre-tax (6%)', k401),
    r('Medical / dental premium', health),
    '',
    r('Net pay', net),
    '',
    'Net pay deposited to Northwind Bank checking ****4821.',
    `Paid time off balance: ${int(rng, 40, 120)}.0 hours. Sick leave balance: ${int(rng, 16, 56)}.0 hours.`,
    'Contoso Ltd, 1 Microsoft Way, Redmond, WA 98052. Payroll questions: payroll@contoso.example.',
  ]
}

function tax(rng: Rng, input: ContentInput, date: string): string[] {
  const year = input.title.match(/20\d\d/)?.[0] ?? String(Number(date.slice(0, 4)) - 1)
  const t = input.title
  if (t.includes('W-2')) {
    const wages = 85000 + int(rng, 0, 2000)
    return [
      `Form W-2  Wage and Tax Statement  ${year}`,
      'Copy B - To Be Filed With Employee\'s FEDERAL Tax Return',
      '',
      'a  Employee\'s social security number   XXX-XX-4417',
      'b  Employer identification number (EIN)   91-1144442',
      'c  Employer: Contoso Ltd, 1 Microsoft Way, Redmond, WA 98052',
      'e  Employee: Alex Morgan, 1428 Elm Street, Springfield, OR 97477',
      '',
      row('1  Wages, tips, other compensation', money(wages * 0.94)),
      row('2  Federal income tax withheld', money(wages * 0.129)),
      row('3  Social security wages', money(wages)),
      row('4  Social security tax withheld', money(wages * 0.062)),
      row('5  Medicare wages and tips', money(wages)),
      row('6  Medicare tax withheld', money(wages * 0.0145)),
      row('12a  D  Elective deferrals 401(k)', money(wages * 0.06)),
      row('16  State wages, tips, etc. (OR)', money(wages * 0.94)),
      row('17  State income tax', money(wages * 0.07)),
      '',
      'This information is being furnished to the Internal Revenue Service.',
    ]
  }
  if (t.includes('1099')) {
    const interest = int(rng, 80, 640) + int(rng, 0, 99) / 100
    return [
      `Form 1099-INT  Interest Income  ${year}`,
      '',
      'PAYER: Northwind Bank, 200 Harbor Blvd, Portland, OR 97204   TIN 93-0412786',
      'RECIPIENT: Alex Morgan   TIN XXX-XX-4417',
      'Account number: ****7710',
      '',
      row('1  Interest income', money(interest)),
      row('2  Early withdrawal penalty', money(0)),
      row('4  Federal income tax withheld', money(0)),
      '',
      'This is important tax information and is being furnished to the IRS. If you are required to file a return, a negligence penalty or other sanction may be imposed on you if this income is taxable and the IRS determines that it has not been reported.',
    ]
  }
  if (t.includes('1098')) {
    return [
      `Form 1098  Mortgage Interest Statement  ${year}`,
      '',
      'RECIPIENT/LENDER: Evergreen Home Loans, PO Box 4410, Seattle, WA 98104',
      'PAYER/BORROWER: Alex Morgan',
      'Property address: 1428 Elm Street, Springfield, OR 97477',
      '',
      row('1  Mortgage interest received', money(11842.66 + int(rng, 0, 400))),
      row('2  Outstanding mortgage principal', money(318420.0)),
      row('3  Mortgage origination date', '06/14/2021'),
      row('10  Property tax paid from escrow', money(4210.38)),
      '',
      'Keep this statement for your records. Interest shown may be deductible on Schedule A.',
    ]
  }
  if (t.includes('1040') && !t.includes('ES')) {
    return [
      `Form 1040  U.S. Individual Income Tax Return  ${year}`,
      'Filing status: Married filing jointly',
      'Your name: Alex Morgan     Spouse: Jordan Morgan',
      'Home address: 1428 Elm Street, Springfield, OR 97477',
      'Dependents: Riley Morgan (child), Sam Morgan (child)',
      '',
      row('1a  Total amount from Form(s) W-2', money(142318)),
      row('2b  Taxable interest', money(412.18)),
      row('11  Adjusted gross income', money(134207.4)),
      row('12  Standard deduction', money(29200)),
      row('15  Taxable income', money(105007.4)),
      row('24  Total tax', money(13148.9)),
      row('25d  Federal income tax withheld', money(14390.22)),
      row('34  Overpaid / refund', money(1241.32)),
      '',
      'Under penalties of perjury, I declare that I have examined this return and accompanying schedules and statements, and to the best of my knowledge and belief, they are true, correct, and complete.',
      'Electronically filed and accepted by the IRS.',
    ]
  }
  if (t.toLowerCase().includes('estimated')) {
    return [
      `Form 1040-ES  Estimated Tax Payment Voucher  ${year}`,
      '',
      'Alex Morgan, 1428 Elm Street, Springfield, OR 97477',
      `Payment date: ${longDate(date)}`,
      row('Amount of estimated tax you are paying', money(1250)),
      '',
      'Paid electronically via IRS Direct Pay. Confirmation number: ' + int(rng, 10000000, 99999999),
    ]
  }
  return [
    'Department of the Treasury',
    'Internal Revenue Service',
    '',
    `Notice date: ${longDate(date)}`,
    `Tax year: ${year}`,
    'Social security number: XXX-XX-4417',
    '',
    ...ADDRESS,
    '',
    `Re: ${t}`,
    '',
    'We received your tax return and have processed it. We made a change to your return because of a difference between the amount of estimated tax payments you claimed and the amount we have on file.',
    `As a result, your refund amount has been adjusted by ${money(int(rng, 40, 380))}. You do not need to do anything if you agree with these changes.`,
    'If you disagree, call us at 1-800-829-0922 within 60 days of the date of this notice. Please have this notice and your return available when you call.',
    'Keep this notice for your records.',
  ]
}

function insurance(rng: Rng, input: ContentInput, date: string): string[] {
  const cor = input.correspondent ?? 'Insurer'
  const auto = /auto|car|vehicle/i.test(input.title) || cor === 'State Farm'
  const premium = auto ? int(rng, 1200, 1700) : int(rng, 1400, 2400)
  return [
    cor.toUpperCase(),
    auto ? 'Auto Policy Declarations' : 'Homeowners Policy Declarations',
    '',
    `Policy number: ${auto ? 'SF' : 'AC'}-${int(rng, 1000000, 9999999)}`,
    `Policy period: ${longDate(date)} - ${longDate(addDays(date, 365))} (12:01 a.m. standard time)`,
    'Named insured: Alex Morgan and Jordan Morgan',
    auto ? 'Vehicle: 2021 Fabrikam Aurora LX  VIN 1FBX4K2R7MA0' + int(rng, 10000, 99999) : 'Insured location: 1428 Elm Street, Springfield, OR 97477',
    '',
    'Coverages and limits',
    ...(auto
      ? [
          row('Bodily injury liability', '$250,000 / $500,000'),
          row('Property damage liability', '$100,000'),
          row('Uninsured motorist', '$250,000 / $500,000'),
          row('Collision (deductible $500)', 'Actual cash value'),
          row('Comprehensive (deductible $250)', 'Actual cash value'),
        ]
      : [
          row('Coverage A - Dwelling', '$425,000'),
          row('Coverage B - Other structures', '$42,500'),
          row('Coverage C - Personal property', '$212,500'),
          row('Coverage E - Personal liability', '$300,000'),
          row('All perils deductible', '$1,000'),
        ]),
    '',
    row('Total annual premium', money(premium)),
    row('Multi-policy discount applied', money(-premium * 0.08)),
    '',
    'This declarations page is part of your policy. Please read your policy carefully and keep it with your important papers.',
    `Your agent: Dana Whitfield, ${cor} Springfield office, (541) 555-0120.`,
  ]
}

function mortgage(rng: Rng, input: ContentInput, date: string): string[] {
  const principal = 512.4 + int(rng, 0, 30)
  const interest = 986.2 - int(rng, 0, 30)
  const escrow = 343.57
  return [
    (input.correspondent ?? 'Evergreen Home Loans').toUpperCase(),
    /closing|agreement|note/i.test(input.title) ? 'Closing Disclosure' : 'Mortgage Statement',
    '',
    ...ADDRESS,
    '',
    'Loan number: 0048-221-7765',
    `Statement date: ${longDate(date)}`,
    `Payment due date: ${longDate(addDays(monthStart(addDays(date, 32)), 0))}`,
    'Property: 1428 Elm Street, Springfield, OR 97477',
    '',
    'Explanation of amount due',
    row('Principal', money(principal)),
    row('Interest', money(interest)),
    row('Escrow (taxes and insurance)', money(escrow)),
    row('Total payment due', money(principal + interest + escrow)),
    '',
    row('Outstanding principal balance', money(318420 - int(rng, 0, 9000))),
    row('Interest rate', '3.625% fixed'),
    row('Escrow balance', money(int(rng, 1800, 3600))),
    '',
    'Your payment is scheduled for automatic withdrawal from Northwind Bank ****4821.',
    'If you are experiencing financial difficulty, HUD-approved housing counselors are available at 1-800-569-4287.',
  ]
}

function letter(rng: Rng, input: ContentInput, date: string): string[] {
  const cor = input.correspondent ?? 'Sender'
  const lines = [cor, '', longDate(date), '', ...ADDRESS, '', `Re: ${input.title}`, '', 'Dear Alex Morgan,', '']
  if (cor === 'Greenleaf Elementary') {
    lines.push(
      `We are writing to share information about "${input.title}" for students in Ms. Alvarez's 3rd grade class.`,
      'Please review the details below and return the signed slip to your child\'s teacher by Friday. Families with questions are welcome to contact the front office at (541) 555-0133.',
      `The event is scheduled for ${longDate(addDays(date, int(rng, 7, 21)))}. Students should bring a packed lunch, a water bottle, and wear comfortable shoes. Chaperone volunteers must have a current background check on file.`,
      'Thank you for your continued support of our Greenleaf learning community.',
      '',
      'Sincerely,',
      'Principal Karen Okafor',
      'Greenleaf Elementary School, 900 Maple Avenue, Springfield, OR',
    )
  } else {
    lines.push(
      `Thank you for being a valued customer of ${cor}. We are writing regarding ${input.title.toLowerCase()}.`,
      `Effective ${longDate(addDays(date, 30))}, the terms described in this letter will apply to your account. No action is required on your part unless you would like to make changes.`,
      'If you have any questions, please contact our customer care team Monday through Friday, 8 a.m. to 6 p.m. We are happy to help.',
      '',
      'Kind regards,',
      `Customer Care, ${cor}`,
    )
  }
  return lines
}

function medical(rng: Rng, input: ContentInput, date: string): string[] {
  const cor = input.correspondent ?? 'Clinic'
  const lab = /lab|blood|result/i.test(input.title)
  return [
    cor,
    '2200 Wellness Way, Suite 140, Springfield, OR 97477  |  (541) 555-0161',
    '',
    lab ? 'LABORATORY RESULTS' : 'VISIT SUMMARY',
    'Patient: Alex Morgan   DOB: 03/14/1987   MRN: 00482193',
    `Date of service: ${longDate(date)}`,
    `Provider: ${cor.startsWith('Dr.') ? 'Anika Patel, MD' : 'Sarah Kim, DDS'}`,
    '',
    ...(lab
      ? [
          'Test                     Result     Reference range',
          `Total cholesterol        ${int(rng, 160, 215)} mg/dL  < 200 mg/dL`,
          `HDL cholesterol          ${int(rng, 45, 70)} mg/dL   > 40 mg/dL`,
          `LDL cholesterol          ${int(rng, 80, 135)} mg/dL  < 130 mg/dL`,
          `Triglycerides            ${int(rng, 70, 160)} mg/dL  < 150 mg/dL`,
          `Glucose, fasting         ${int(rng, 78, 99)} mg/dL   70-99 mg/dL`,
          `Hemoglobin A1c           ${(5 + rng() * 0.6).toFixed(1)} %       < 5.7 %`,
        ]
      : [
          'Reason for visit: Annual wellness exam',
          `Vitals: BP ${int(rng, 112, 128)}/${int(rng, 70, 82)}  HR ${int(rng, 58, 76)}  Temp 98.4F  Weight ${int(rng, 150, 180)} lb`,
          'Assessment: Healthy adult. No acute concerns. Immunizations reviewed; influenza vaccine administered today.',
          'Plan: Continue current exercise routine. Repeat fasting lipid panel in 12 months. Follow up as needed.',
        ]),
    '',
    'Please review your results in the patient portal. If you have questions, message your care team or call the clinic.',
    'This document contains protected health information. Store it securely.',
  ]
}

function contract(rng: Rng, input: ContentInput, date: string): string[] {
  const cor = input.correspondent ?? 'Company'
  return [
    input.title.toUpperCase(),
    '',
    `This agreement is entered into on ${longDate(date)} between ${cor} ("Company") and Alex Morgan ("Customer").`,
    '',
    '1. Scope. The Company agrees to provide the goods and services described in Schedule A in accordance with the terms of this agreement.',
    `2. Term. This agreement begins on the effective date and continues for ${int(rng, 12, 60)} months unless terminated earlier as provided herein.`,
    '3. Payment. Customer agrees to pay all amounts when due. Late payments may incur a fee of 1.5% per month on the outstanding balance.',
    '4. Termination. Either party may terminate this agreement with thirty (30) days written notice.',
    '5. Confidentiality. Each party shall keep confidential any non-public information received from the other party.',
    '6. Governing law. This agreement is governed by the laws of the State of Oregon.',
    '',
    'IN WITNESS WHEREOF, the parties have executed this agreement as of the date first written above.',
    '',
    `${cor}: ______________________        Customer: Alex Morgan`,
  ]
}

function warranty(rng: Rng, input: ContentInput, date: string): string[] {
  const cor = input.correspondent ?? 'Manufacturer'
  const years = int(rng, 1, 5)
  return [
    cor.toUpperCase(),
    'Limited Warranty Certificate',
    '',
    `Product: ${input.title.replace(/warranty/i, '').trim() || 'Product'}`,
    `Serial number: ${String.fromCharCode(65 + int(rng, 0, 25))}${int(rng, 10000000, 99999999)}`,
    `Date of purchase: ${longDate(date)}`,
    `Warranty period: ${years} year${years > 1 ? 's' : ''} parts and labor (until ${longDate(addDays(date, 365 * years))})`,
    '',
    `${cor} warrants this product to be free from defects in materials and workmanship under normal use for the warranty period stated above.`,
    'This warranty does not cover damage caused by accident, misuse, unauthorized modification, or normal wear and tear.',
    'To make a claim, keep your original receipt and contact customer support with the serial number shown on this certificate.',
  ]
}

function note(rng: Rng, input: ContentInput, date: string): string[] {
  return [
    input.title,
    '',
    `Written ${longDate(date)}.`,
    '',
    'Things to remember:',
    '- Renewal paperwork goes in the Home folder once signed.',
    `- Call the office back before ${longDate(addDays(date, int(rng, 3, 10)))} to confirm.`,
    '- Spare keys: neighbor at 1432 Elm (Pat), and the lockbox code is in the password manager.',
    '- Water shutoff valve is in the garage behind the shelf.',
    '',
    'Emergency contacts: Jordan (541) 555-0177, Dr. Patel Family Clinic (541) 555-0161, Riverside Dental (541) 555-0190.',
  ]
}

function photo(_rng: Rng, input: ContentInput, date: string): string[] {
  return [input.title, `Captured ${longDate(date)}.`, 'No machine-readable text was detected on most of this image.']
}

const GENERATORS: Record<Kind, (rng: Rng, input: ContentInput, date: string) => string[]> = {
  bank,
  utility,
  invoice,
  receipt,
  payslip,
  tax,
  insurance,
  letter,
  medical,
  contract,
  warranty,
  mortgage,
  note,
  photo,
}

export function generateContent(input: ContentInput): string {
  const rng = rngFor(`content:${input.id}:${input.title}`)
  const date = input.date ?? '2026-12-11'
  return GENERATORS[input.kind](rng, input, date).join('\n')
}

export function filler(rng: Rng, paragraphs: number): string[] {
  const sentences = [
    'The information in this document is provided for your records and should be retained according to your retention schedule.',
    'Please review all details carefully and notify us promptly of any discrepancies.',
    'Amounts shown are in U.S. dollars unless otherwise indicated.',
    'Terms and conditions are subject to change with notice as required by applicable law.',
    'For accessibility accommodations or a copy of this document in another format, please contact customer service.',
    'Electronic delivery of documents can be enabled in your online account preferences.',
    'Nothing in this notice modifies the terms of your existing agreement except as expressly stated.',
    'We value your privacy; see our privacy notice for details on how we collect and use information.',
  ]
  const out: string[] = []
  for (let p = 0; p < paragraphs; p++) {
    out.push(pickSome(rng, sentences, int(rng, 3, 5)).join(' '), '')
  }
  out.push(pick(rng, ['End of document.', 'Thank you.', 'Page intentionally continued.']))
  return out
}
