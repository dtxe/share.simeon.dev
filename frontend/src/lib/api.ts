import { advanceIdentity, identityGeneration } from './identity.ts'
import type {
  AuthenticationResponseJSON,
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
  RegistrationResponseJSON,
} from '@simplewebauthn/browser'

export interface ReceiptReview {
  itemsNeedReview?: boolean
  totalNeedsReview?: boolean
  totalSource?: 'derived' | 'scanned' | 'entered' | 'unknown'
}

export interface SessionSummary extends ReceiptReview {
  billRevision?: string
  currencyReview?: boolean
  receiptVersion?: string
  receiptKind?: 'photo' | 'pdf_preview' | 'none' | 'unknown'
  id: string
  title: string | null
  restaurantName: string | null
  billDate: string | null
  subtotalCents: number
  totalPaidCents: number | null
  notes: string | null
  hasReceipt: boolean
  shareLinkExists: boolean
  shareLinkAvailable: boolean
  shareUrl: string | null
  createdAt: string
  updatedAt: string
}

export interface Person {
  id: string
  sessionId: string
  name: string
  sortOrder: number
}

export interface Dish {
  id: string
  sessionId: string
  name: string
  unitPriceCents: number
  sortOrder: number
  source: 'manual' | 'llm_extracted'
}

export interface Portion {
  dishId: string
  personId: string
  shares: number
}

export interface BreakdownResult {
  subtotalCents: number
  people: { personId: string; owedCents: number }[]
  unassignedDishIds: string[] | null
}

export interface RemovedDish {
  deletionId: string
  dishId: string
  name: string
  unitPriceCents: number
  quantity: number
  expiresAt: string
}

export interface DishEdit {
  editId: string
  dishId: string
  name: string
  unitPriceCents: number
  previousName: string | null
  previousUnitPriceCents: number | null
  expiresAt: string
}

export type DishChange = RemovedDish | DishEdit

export interface SessionDetail {
  recentEdits?: DishEdit[]
  recentlyRemoved?: RemovedDish[]
  session: SessionSummary
  people: Person[]
  dishes: Dish[]
  portions: Portion[]
}

export interface TabTotals {
  subtotalCents: number; knownTotalPaidCents: number; allocatedCents: number; mappedCents: number
  pendingCents: number; allocationGapCents: number; missingTotalCount: number
  unassignedDishCount: number; pendingPeopleCount: number; complete: boolean
}
export type TabPaymentInput = { fromId: string; toId: string; amountCents: number }
export type TabPaymentChange = { revision: string } & (
  | { payer: { billId: string; personId: string } }
  | { payment: TabPaymentInput }
  | { removePaymentId: string }
)
export interface TabBill extends ReceiptReview {
  dishCount?: number; peopleCount?: number
  payerId: string | null
  id: string; title: string; billDate: string | null; subtotalCents: number; totalPaidCents: number | null
  allocatedCents: number; allocationGapCents: number; unassignedDishCount: number; missingTotal: boolean
}
export interface TabListItem { id: string; title: string; billCount: number; createdAt: string; updatedAt: string }
export interface TabDetail {
  agentEnabled?: boolean
  id: string; title: string; notes: string | null; revision: string; createdAt: string; updatedAt: string
  shareLinkExists: boolean; shareUrl: string | null; editUrl?: string; bills: TabBill[]
  payments: (TabPaymentInput & { id: string; createdAt: string })[]
  people: { id: string; name: string; balanceCents: number | null; owedCents: number; contributions: { billId: string; owedCents: number }[] }[]
  billPeople: { id: string; billId: string; name: string; tabPersonId: string | null; owedCents: number }[]
  suggestedPeople: { name: string; personIds: string[] }[]; totals: TabTotals
}
export type SharedTabPayment = { fromName: string; toName: string; amountCents: number; createdAt: string }
export interface PublicTabView {
  paymentHistory: SharedTabPayment[]
  title: string; notes: string | null; totals: TabTotals
  bills: (Omit<TabBill, 'id' | 'payerId'> & { key: string; receiptKey: string | null; payerName: string | null })[]
  people: { key: string; name: string; balanceCents?: number | null; owedCents: number; pending: boolean; contributions: { billKey: string; owedCents: number }[] }[]
}
export type TabGroup = { id?: string; name: string; personIds: string[] }
type ShareResponse = { viewToken: string | null; shareUrl: string | null; shareLinkExists: boolean; shareLinkAvailable: boolean }

class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

// The backend is the real authorization boundary (owner checks on every
// bill route) — this just lets screens recognize a 401/403 from a query and
// show something better than a stuck loading state.
export function isAuthError(err: unknown): boolean {
  return err instanceof ApiError && (err.status === 401 || err.status === 403)
}

// Non-GET requests carry this header so the backend's Origin+header CSRF
// check (relied on since SameSite=Lax cookies alone aren't sufficient) can
// tell a same-origin fetch/XHR apart from a cross-site HTML form post —
// forms can't set custom headers, but this can't be spoofed cross-origin
// without triggering a CORS preflight that our origin allowlist blocks.
const CSRF_HEADERS = { 'X-Requested-With': 'XMLHttpRequest' }

// Dynamic path segments (session/person/dish ids, share tokens) come from
// route params or server responses — encode them so a value containing
// `/`, `?`, `#`, etc. can't reshape the request path.
function ifMatch(revision?: string) {
  return revision ? { headers: { 'If-Match': `"${revision}"` } } : {}
}

function enc(segment: string): string {
  return encodeURIComponent(segment)
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const method = (init?.method ?? 'GET').toUpperCase()
  const generation = identityGeneration()
  const identityRequest = path === '/auth/otp/verify' || path === '/auth/email-link/verify' || path === '/auth/logout' || path.startsWith('/auth/passkey/login/verify')
  const csrfHeaders = method === 'GET' || method === 'HEAD' ? {} : CSRF_HEADERS
  const res = await fetch(`/api${path}`, {
    credentials: 'include',
    ...init,
    headers: { 'Content-Type': 'application/json', ...csrfHeaders, ...init?.headers },
  })
  if (!identityRequest && generation !== identityGeneration()) throw new Error('Identity changed')
  if (!res.ok) {
    let message = `Request failed: HTTP ${res.status}`
    try {
      const body = await res.json()
      if (body?.error) message = body.error
    } catch {
      // ignore non-JSON error bodies
    }
    throw new ApiError(res.status, message)
  }
  if (method !== 'GET' && method !== 'HEAD') {
    if (identityRequest) {
      advanceIdentity()
      window.dispatchEvent(new Event('share:identity-changed'))
    } else if (/^\/(sessions|people|dishes|portions)(\/|$)/.test(path)) {
      window.dispatchEvent(new Event('share:bill-changed'))
    }
  }
  if (res.status === 204 || res.headers.get('content-length') === '0') {
    return undefined as T
  }
  const result = await res.json() as T
  if (!identityRequest && generation !== identityGeneration()) throw new Error('Identity changed')
  return result
}

export type GuestTabDetail = Pick<TabDetail, 'agentEnabled' | 'id' | 'title' | 'notes' | 'revision' | 'bills' | 'billPeople' | 'suggestedPeople' | 'totals'> & {
  people: (TabDetail['people'][number] & { displayName: string })[]
  paymentHistory: SharedTabPayment[]
}
type GuestSession = Omit<SessionDetail, 'session' | 'recentEdits' | 'recentlyRemoved'> & {
  session: ReceiptReview & Pick<SessionSummary, 'billRevision' | 'receiptKind' | 'currencyReview' | 'receiptVersion' | 'id' | 'title' | 'restaurantName' | 'subtotalCents' | 'totalPaidCents' | 'hasReceipt'>
}

function billEditor<Detail, Created>(prefix: string) {
  const credentials = prefix ? 'omit' : 'include'
  const send = <T>(path: string, init?: RequestInit) => request<T>(prefix + path, { ...init, credentials })
  return {
    createSession: () => send<Created>('/sessions', { method: 'POST' }),
    getSession: (id: string) => send<Detail>(`/sessions/${enc(id)}`),
    updateSession: (
      id: string,
      patch: Partial<{ billRevision: string; confirmItems: boolean; title: string; restaurantName: string; billDate: string; totalPaidCents: number; notes: string }>,
    ) => send<void>(`/sessions/${enc(id)}`, { method: 'PATCH', body: JSON.stringify(patch) }),

    addPerson: (sessionId: string, name: string) =>
      send<Person>(`/sessions/${enc(sessionId)}/people`, { method: 'POST', body: JSON.stringify({ name }) }),
    renamePerson: (personId: string, name: string, revision?: string) =>
      send<void>(`/people/${enc(personId)}`, { method: 'PATCH', ...ifMatch(revision), body: JSON.stringify({ name }) }),
    deletePerson: (personId: string, revision?: string) => send<void>(`/people/${enc(personId)}`, { method: 'DELETE', ...ifMatch(revision) }),

    addDish: (sessionId: string, dish: { name: string; unitPriceCents: number }) =>
      send<Dish>(`/sessions/${enc(sessionId)}/dishes`, { method: 'POST', body: JSON.stringify(dish) }),
    updateDish: (dishId: string, patch: Partial<{ name: string; unitPriceCents: number }>, revision?: string) =>
      send<{ editId: string } | void>(`/dishes/${enc(dishId)}`, { method: 'PATCH', ...ifMatch(revision), body: JSON.stringify(patch) }),
    deleteDish: (dishId: string, revision?: string) => send<void>(`/dishes/${enc(dishId)}`, { method: 'DELETE', ...ifMatch(revision) }),

    upsertPortion: (dishId: string, personId: string, shares: number, revision?: string) =>
      send<void>('/portions', { method: 'PUT', ...ifMatch(revision), body: JSON.stringify({ dishId, personId, shares }) }),

    splitEvenly: (sessionId: string, billRevision: string, dishId: string, people: Person[]) =>
      send<void>(`/sessions/${enc(sessionId)}/assignments`, {
        method: 'PUT',
        body: JSON.stringify({ billRevision, assignment: { dishId, shares: people.map(p => ({ personId: p.id, shares: 1 })) } }),
      }),

    uploadReceipt: async (sessionId: string, file: File | Blob, billRevision?: string) => {
      const form = new FormData()
      form.append('receipt', file, 'receipt.jpg')
      if (billRevision) form.append('billRevision', billRevision)
      const res = await fetch(`/api${prefix}/sessions/${enc(sessionId)}/receipt`, {
        method: 'POST',
        credentials,
        headers: CSRF_HEADERS,
        body: form,
      })
      if (!res.ok) {
        let message = ''
        try {
          const body = await res.json()
          if (body?.error) message = body.error
        } catch {
          // ignore non-JSON error bodies
        }
        throw new ApiError(res.status, message || `Upload failed: HTTP ${res.status}.`)
      }
      if (!prefix) window.dispatchEvent(new Event('share:bill-changed'))
      return (await res.json() as { billRevision: string }).billRevision
    },
    receiptUrl: (sessionId: string, revision?: string) => `/api${prefix}/sessions/${enc(sessionId)}/receipt${revision ? '?v=' + enc(revision) : ''}`,

    extract: (sessionId: string, revision: string) =>
      send<{
        restaurantName?: string
        date?: string
        subtotalCents?: number
        feesCents?: number
        tipCents?: number
        totalPaidCents?: number
        items: { name: string; priceCents: number }[]
      }>(`/sessions/${enc(sessionId)}/extract`, { method: 'POST', headers: { 'If-Match': `"${revision}"` } }),
  }
}

export function guestApi(token: string) {
  const prefix = `/tab-edit/${enc(token)}`
  return {
    ...billEditor<GuestSession, { id: string }>(prefix),
    getTab: () => request<GuestTabDetail>(prefix, { credentials: 'omit' }),
    updateTab: (patch: { revision: string; title: string; notes: string }) =>
      request<GuestTabDetail>(prefix, { method: 'PATCH', credentials: 'omit', body: JSON.stringify(patch) }),
    saveTabPeople: (revision: string, people: TabGroup[]) =>
      request<GuestTabDetail>(`${prefix}/people`, { method: 'PUT', credentials: 'omit', body: JSON.stringify({ revision, people }) }),
  }
}

export const api = {
  ...billEditor<SessionDetail, SessionSummary>(''),
  tabEditLink: (id: string, rotate = false) => request<{ editUrl: string }>(`/tabs/${enc(id)}/edit-link${rotate ? '/rotate' : ''}`, { method: 'POST' }),
  revokeTabEditLink: (id: string) => request<void>(`/tabs/${enc(id)}/edit-link`, { method: 'DELETE' }),
  getTabs: () => request<TabListItem[]>('/me/tabs'),
  getTab: (id: string) => request<TabDetail>(`/tabs/${enc(id)}`),
  createTabBill: (id: string) => request<{ id: string }>(`/tabs/${enc(id)}/sessions`, { method: 'POST' }),
  createTab: (title: string, billIds: string[]) => request<TabDetail>('/tabs', { method: 'POST', body: JSON.stringify({ title, billIds }) }),
  updateTab: (id: string, patch: TabPaymentChange | { revision: string; title?: string; notes?: string; billIds?: string[] }) => request<TabDetail>(`/tabs/${enc(id)}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  saveTabPeople: (id: string, revision: string, people: TabGroup[]) => request<TabDetail>(`/tabs/${enc(id)}/people`, { method: 'PUT', body: JSON.stringify({ revision, people }) }),
  resolveTabPerson: (id: string, input: { revision: string; personId: string; tabPersonId?: string; name?: string }) =>
    request<TabDetail>(`/tabs/${enc(id)}/people/resolve`, { method: 'POST', body: JSON.stringify(input) }),
  deleteTab: (id: string) => request<void>(`/tabs/${enc(id)}`, { method: 'DELETE' }),
  shareTab: (id: string) => request<ShareResponse>(`/tabs/${enc(id)}/share`, { method: 'POST' }),
  rotateTabShare: (id: string) => request<ShareResponse>(`/tabs/${enc(id)}/share/rotate`, { method: 'POST' }),
  revokeTabShare: (id: string) => request<void>(`/tabs/${enc(id)}/share`, { method: 'DELETE' }),
  publicTabReceiptUrl: (token: string, key: string) => `/api/tab-view/${enc(token)}/receipts/${enc(key)}`,
  getPublicTab: (token: string) => request<PublicTabView>(`/tab-view/${enc(token)}`, { credentials: 'omit' }),
  deleteSession: (id: string) => request<void>(`/sessions/${enc(id)}`, { method: 'DELETE' }),
  getMe: () => request<{ email: string | null; hasEmail: boolean; hasBills: boolean; hasPasskey: boolean; passkeysEnabled: boolean; emailLinksEnabled: boolean; agentEnabled?: boolean }>('/me'),
  getMyBills: () => request<SessionSummary[]>('/me/bills'),

  beginPasskeyRegistration: () =>
    request<{ ceremonyId: string; options: PublicKeyCredentialCreationOptionsJSON }>('/auth/passkey/register/options', {
      method: 'POST',
    }),
  finishPasskeyRegistration: (ceremonyId: string, response: RegistrationResponseJSON) =>
    request<void>(`/auth/passkey/register/verify?ceremonyId=${encodeURIComponent(ceremonyId)}`, {
      method: 'POST',
      body: JSON.stringify(response),
    }),
  beginPasskeyLogin: () =>
    request<{ ceremonyId: string; options: PublicKeyCredentialRequestOptionsJSON }>('/auth/passkey/login/options', {
      method: 'POST',
    }),
  finishPasskeyLogin: (ceremonyId: string, response: AuthenticationResponseJSON) =>
    request<void>(`/auth/passkey/login/verify?ceremonyId=${encodeURIComponent(ceremonyId)}`, {
      method: 'POST',
      body: JSON.stringify(response),
    }),

  replaceDishes: (
    sessionId: string,
    dishes: { name: string; unitPriceCents: number; source?: string }[],
  ) => request<Dish[]>(`/sessions/${enc(sessionId)}/dishes/bulk`, { method: 'POST', body: JSON.stringify({ dishes }) }),

  undoDishEdit: (sessionId: string, editId: string) =>
    request<void>(`/sessions/${enc(sessionId)}/dishes/undo-edit`, { method: 'POST', body: JSON.stringify({ editId }) }),

  restoreDish: (sessionId: string, deletionId: string) =>
    request<void>(`/sessions/${enc(sessionId)}/dishes/restore`, { method: 'POST', body: JSON.stringify({ deletionId }) }),

  getBreakdown: (sessionId: string) =>
    request<{ session: SessionSummary; result: BreakdownResult }>(`/sessions/${enc(sessionId)}/breakdown`),

  requestEmailLink: (body: { email: string } | { priorToken: string }) =>
    request<Record<string, never>>('/auth/email-link/request', { method: 'POST', body: JSON.stringify(body) }),
  verifyEmailLink: (token: string, confirmSwitch = false) =>
    request<{ billId?: string }>('/auth/email-link/verify', { method: 'POST', body: JSON.stringify({ token, confirmSwitch }) }),

  requestOtp: (email: string) => request<void>('/auth/otp/request', { method: 'POST', body: JSON.stringify({ email }) }),
  verifyOtp: (email: string, code: string) =>
    request<void>('/auth/otp/verify', { method: 'POST', body: JSON.stringify({ email, code }) }),
  logout: () => request<void>('/auth/logout', { method: 'POST' }),

  createShare: (sessionId: string) =>
    request<{ viewToken: string | null; shareUrl: string | null; shareLinkExists: boolean; shareLinkAvailable: boolean }>(`/sessions/${enc(sessionId)}/share`, { method: 'POST' }),
  revokeShare: (sessionId: string) => request<void>(`/sessions/${enc(sessionId)}/share`, { method: 'DELETE' }),
  rotateShare: (sessionId: string) =>
    request<{ viewToken: string; shareUrl: string; shareLinkExists: boolean; shareLinkAvailable: boolean }>(`/sessions/${enc(sessionId)}/share/rotate`, { method: 'POST' }),

  getPublicView: (token: string) =>
    request<{
      title: string | null
      restaurantName: string | null
      billDate: string | null
      subtotalCents: number
      totalPaidCents: number | null
      notes: string | null
      receiptVersion?: string
      provisional?: boolean
      hasReceipt: boolean
      people: { id: string; name: string; sortOrder: number }[]
      dishes?: { id: string; name: string; unitPriceCents: number }[]
      portions?: { dishId: string; personId: string; shares: number }[]
      result: BreakdownResult
    }>(`/view/${enc(token)}`),
  publicReceiptUrl: (token: string, revision?: string) => `/api/view/${enc(token)}/receipt${revision ? '?v=' + enc(revision) : ''}`,
}

export { ApiError }
