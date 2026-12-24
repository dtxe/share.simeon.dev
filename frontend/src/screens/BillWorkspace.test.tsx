import { expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Route, Router, Switch } from 'wouter'
import userEvent from '@testing-library/user-event'
import { memoryLocation } from 'wouter/memory-location'
import { api, ApiError, type SessionDetail, type TabDetail } from '../lib/api'
import BillWorkspace from './BillWorkspace'

vi.mock('../components/AppHeader', () => ({ AppHeader: () => null }))
vi.mock('../lib/image', () => ({ toUploadableImage: async (file: File) => file }))

const detail: SessionDetail = {
  session: { id: 'test', title: 'Example', restaurantName: null, billDate: null, subtotalCents: 100,
    totalPaidCents: 100, notes: null, hasReceipt: false, shareLinkExists: false,
    shareLinkAvailable: false, shareUrl: null, createdAt: '2026-11-09', updatedAt: '2026-11-09' },
  people: [{ id: 'alex', sessionId: 'test', name: 'Alex', sortOrder: 0 }],
  dishes: [{ id: 'food', sessionId: 'test', name: 'Food', unitPriceCents: 100, sortOrder: 0, source: 'manual' }],
  portions: [{ dishId: 'food', personId: 'alex', shares: 1 }],
}
function mount(data: SessionDetail) {
  vi.spyOn(api, 'getSession').mockResolvedValue(data)
  const { hook } = memoryLocation({ path: '/bill/test' })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><Router hook={hook}><Route path="/bill/:id"><BillWorkspace /></Route></Router></QueryClientProvider>)
  return client
}

function mountNew() {
  const location = memoryLocation({ path: '/' })
  const { hook } = location
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><Router hook={hook}><Switch>
    <Route path="/">{() => <BillWorkspace key="new" />}</Route>
    <Route path="/bill/:id">{(params) => <BillWorkspace key={params.id} />}</Route>
    <Route path="/history">History destination</Route>
  </Switch></Router></QueryClientProvider>)
  return Object.assign(userEvent.setup(), { location })
}

it('starts with item entry and holds assignment until there are items and people', () => {
  mountNew()
  expect(screen.getByRole('button', { name: 'Receipt & items' }).getAttribute('aria-expanded')).toBe('true')
  expect(screen.queryByRole('button', { name: /Divvy up/ })).toBeNull()
  expect(screen.getByRole('button', { name: 'Review split' })).toHaveProperty('disabled', true)
  expect(screen.queryByText(/does not make payments/)).toBeNull()
})

it('opens assignment when an existing complete bill hydrates', async () => {
  mount(detail)
  await waitFor(() => expect(screen.getByRole('button', { name: 'Divvy up' }).getAttribute('aria-expanded')).toBe('true'))
  expect(screen.getByRole('button', { name: 'Review split' })).toHaveProperty('disabled', false)
  expect(screen.getByRole('status').textContent).toBe('1/1 assigned')
  expect(screen.getByRole('button', { name: /Receipt & items/ }).getAttribute('aria-expanded')).toBe('false')
})
it('opens the first incomplete section rather than treating hydration as user completion', async () => {
  mount({ ...detail, session: { ...detail.session, totalPaidCents: null } })
  expect(await screen.findByRole('button', { name: 'Preview incomplete' })).toHaveProperty('disabled', false)
  await waitFor(() => expect(screen.getByRole('button', { name: 'Total paid' }).getAttribute('aria-expanded')).toBe('true'))
  expect(screen.getByRole('button', { name: /Receipt & items/ }).getAttribute('aria-expanded')).toBe('false')
})

it('transfers an unsaved item and focus when adding people creates the first session', async () => {
  vi.spyOn(api, 'createSession').mockResolvedValue(detail.session)
  vi.spyOn(api, 'addPerson').mockResolvedValue(detail.people[0])
  vi.spyOn(api, 'getSession').mockResolvedValue({ ...detail, dishes: [], portions: [] })
  const add = vi.spyOn(api, 'addDish')
  const user = mountNew()
  await user.type(screen.getByLabelText('Item name'), 'Dumplings')
  await user.type(screen.getByLabelText('Price ($)'), '6.00')
  await user.click(screen.getByRole('button', { name: 'Receipt & items' }))
  expect(screen.getByRole('button', { name: /Receipt & items.*Item pending/ })).toBeTruthy()
  await user.click(screen.getByRole('button', { name: "Who's in" }))
  await user.type(screen.getByPlaceholderText('One name per line'), 'Alex')
  await user.click(screen.getByRole('button', { name: 'Add everyone' }))
  await waitFor(() => expect(api.getSession).toHaveBeenCalledWith('test'))
  expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe('Dumplings')
  expect((screen.getByLabelText('Price ($)') as HTMLInputElement).value).toBe('6.00')
  expect(document.activeElement).toBe(screen.getByLabelText('Item name'))
  expect(add).not.toHaveBeenCalled()
})

it('focuses a fresh empty item row after the first successful item creates a bill', async () => {
  vi.spyOn(api, 'createSession').mockResolvedValue(detail.session)
  vi.spyOn(api, 'addDish').mockResolvedValue(detail.dishes[0])
  vi.spyOn(api, 'getSession').mockResolvedValue({ ...detail, people: [], portions: [] })
  const user = mountNew()
  await user.type(screen.getByLabelText('Item name'), 'Food')
  await user.type(screen.getByLabelText('Price ($)'), '1.00')
  await user.keyboard('{Enter}')
  await screen.findByLabelText('Name for Food')
  expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe('')
  expect(document.activeElement).toBe(screen.getByLabelText('Item name'))
})

const receiptPhoto = new File(['fake'], 'receipt.jpg', { type: 'image/jpeg' })
const scannedBill = { ...detail, session: { ...detail.session, hasReceipt: true }, people: [], portions: [] }

it.each(['first upload', 're-upload'])('shows both receipt steps and prevents competing writes during %s', async (scan) => {
  let finishUpload!: () => void
  let finishScan!: (result: Awaited<ReturnType<typeof api.extract>>) => void
  vi.spyOn(api, 'createSession').mockResolvedValue(detail.session)
  vi.spyOn(api, 'uploadReceipt').mockReturnValue(new Promise(resolve => { finishUpload = resolve }))
  const extract = vi.spyOn(api, 'extract').mockReturnValue(new Promise(resolve => { finishScan = resolve }))
  const add = vi.spyOn(api, 'addDish')
  const user = scan === 'first upload' ? mountNew() : userEvent.setup()
  if (scan === 'first upload') {
    vi.spyOn(api, 'getSession').mockResolvedValue(scannedBill)
  } else {
    mount(scannedBill)
    await screen.findByRole('button', { name: 'Re-upload photo' })
  }
  const file = document.querySelector('input[type=file]') as HTMLInputElement
  await user.upload(file, receiptPhoto)
  await screen.findByText('Uploading photo…')
  const status = screen.getByRole('status', { name: 'Receipt scan' })
  expect(status.textContent).toContain('Processing receipt')
  expect(status.textContent).not.toContain('Photo uploaded')
  expect(file.disabled).toBe(true)
  expect(extract).not.toHaveBeenCalled()

  await act(async () => { finishUpload() })
  await screen.findByText('Processing receipt…')
  expect(screen.getByRole('status', { name: 'Receipt scan' })).toBe(status)
  expect(status.textContent).toContain('Photo uploaded')
  expect(status.textContent).toContain('Reading items and prices')
  expect(status.textContent).not.toContain('Uploading photo')
  expect(extract).toHaveBeenCalledTimes(1)
  expect((screen.getByLabelText('Item name') as HTMLInputElement).readOnly).toBe(true)
  await user.type(screen.getByLabelText('Item name'), 'Manual')
  await user.click(screen.getByRole('button', { name: 'Add item' }))
  expect(add).not.toHaveBeenCalled()

  await act(async () => { finishScan({ items: [{ name: 'Food', priceCents: 100 }] }) })
  await screen.findByRole('button', { name: 'Re-upload photo' })
  expect(screen.queryByText('Processing receipt…')).toBeNull()
  expect((screen.getByLabelText('Item name') as HTMLInputElement).readOnly).toBe(false)
})

it('offers another upload without starting processing when upload fails', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  vi.spyOn(api, 'createSession').mockResolvedValue(detail.session)
  vi.spyOn(api, 'getSession').mockResolvedValue({ ...detail, dishes: [], portions: [] })
  vi.spyOn(api, 'uploadReceipt').mockRejectedValue(new Error('offline'))
  const extract = vi.spyOn(api, 'extract')
  const user = mountNew()
  await user.upload(document.querySelector('input[type=file]') as HTMLInputElement, receiptPhoto)
  expect((await screen.findByRole('alert')).textContent).toBe('Upload failed. Try again.')
  expect(extract).not.toHaveBeenCalled()
  expect(await screen.findByRole('button', { name: /Scan receipt/ })).toBeTruthy()
})

it.each([422, 429, 503])('confirms the photo was saved on processing error %i', async (code) => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  vi.spyOn(api, 'createSession').mockResolvedValue(detail.session)
  vi.spyOn(api, 'getSession').mockResolvedValue({ ...scannedBill, dishes: [] })
  vi.spyOn(api, 'uploadReceipt').mockResolvedValue(undefined)
  vi.spyOn(api, 'extract').mockRejectedValue(new ApiError(code, '10 scans per hour'))
  const user = mountNew()
  await user.upload(document.querySelector('input[type=file]') as HTMLInputElement, receiptPhoto)
  await screen.findByRole('button', { name: 'View receipt photo' })
  const message = screen.getByRole('alert').textContent
  expect(message).toContain('Photo uploaded')
  if (code === 429) expect(message).toContain('10 scans per hour')
  expect(!!screen.queryByRole('button', { name: 'Re-upload photo' })).toBe(code === 422)
  expect((screen.getByLabelText('Item name') as HTMLInputElement).readOnly).toBe(false)
})

it('requires adding or explicitly discarding a draft before scanning', async () => {
  const upload = vi.spyOn(api, 'uploadReceipt')
  const user = mountNew()
  await user.type(screen.getByLabelText('Item name'), 'Dumplings')
  expect((screen.getByRole('button', { name: 'Scan receipt — photo or upload' }) as HTMLButtonElement).disabled).toBe(true)
  await user.click(screen.getByRole('button', { name: 'Discard pending item' }))
  expect((screen.getByRole('button', { name: 'Scan receipt — photo or upload' }) as HTMLButtonElement).disabled).toBe(false)
  expect(upload).not.toHaveBeenCalled()
})

it('waits for total saves and invalidates cached server breakdowns before review', async () => {
  let finish!: () => void
  const update = vi.spyOn(api, 'updateSession').mockReturnValue(new Promise<void>((resolve) => { finish = resolve }))
  const client = mount(detail)
  client.setQueryData(['breakdown', 'test'], { old: true })
  const user = userEvent.setup()
  await screen.findByRole('button', { name: 'Divvy up' })
  await user.click(screen.getByRole('button', { name: /Total paid/ }))
  vi.spyOn(api, 'getSession').mockResolvedValue({ ...detail, session: { ...detail.session, totalPaidCents: 200 } })
  const input = screen.getByLabelText('Total paid, including tax, fees and tip ($)')
  await user.clear(input)
  await user.type(input, '2.00')
  fireEvent.blur(input)
  await waitFor(() => expect(update).toHaveBeenCalledTimes(1))
  expect((screen.getByRole('button', { name: /Review split/ }) as HTMLButtonElement).disabled).toBe(true)
  finish()
  await waitFor(() => expect((screen.getByRole('button', { name: /Review split/ }) as HTMLButtonElement).disabled).toBe(false))
  expect(client.getQueryState(['breakdown', 'test'])?.isInvalidated).toBe(true)
})

it('keeps Tab context and waits for draft saves and refreshed source data before returning', async () => {
  const tab: TabDetail = {
    id: '11111111-1111-4111-8111-111111111111', title: 'Weekend', notes: null, revision: 'r1', createdAt: '', updatedAt: '', shareLinkExists: false, shareUrl: null,
    bills: [{ id: 'test', title: 'Example', billDate: null, subtotalCents: 100, totalPaidCents: 100, allocatedCents: 100, allocationGapCents: 0, unassignedDishCount: 0, missingTotal: false }],
    people: [], billPeople: [], suggestedPeople: [],
    totals: { subtotalCents: 100, knownTotalPaidCents: 100, allocatedCents: 100, mappedCents: 100, pendingCents: 0, allocationGapCents: 0, missingTotalCount: 0, unassignedDishCount: 0, pendingPeopleCount: 0, complete: true },
  }
  vi.spyOn(api, 'getSession').mockResolvedValue(detail)
  vi.spyOn(api, 'getTab').mockResolvedValue(tab)
  let finish!: () => void
  const update = vi.spyOn(api, 'updateSession').mockReturnValue(new Promise<void>(resolve => { finish = resolve }))
  const location = memoryLocation({ path: '/bill/test' })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><Router hook={location.hook} searchHook={() => '?tab=11111111-1111-4111-8111-111111111111&focus=total'}><Switch>
    <Route path="/bill/:id"><BillWorkspace /></Route>
    <Route path="/tab/:id">Tab destination</Route>
  </Switch></Router></QueryClientProvider>)
  const input = await screen.findByLabelText('Total paid, including tax, fees and tip ($)')
  await waitFor(() => expect(screen.getByRole('button', { name: 'Total paid' }).getAttribute('aria-expanded')).toBe('true'))
  await waitFor(() => expect((screen.getByRole('button', { name: 'Back to Tab' }) as HTMLButtonElement).disabled).toBe(false))
  const user = userEvent.setup()
  await user.clear(input)
  await user.type(input, '2.00')
  expect((screen.getByRole('button', { name: 'Back to Tab' }) as HTMLButtonElement).disabled).toBe(true)
  vi.spyOn(api, 'getSession').mockResolvedValue({ ...detail, session: { ...detail.session, totalPaidCents: 200 } })
  fireEvent.blur(input)
  await waitFor(() => expect(update).toHaveBeenCalledExactlyOnceWith('test', { totalPaidCents: 200 }))
  expect((screen.getByRole('button', { name: 'Saving changes…' }) as HTMLButtonElement).disabled).toBe(true)
  await act(async () => { finish() })
  await waitFor(() => expect((screen.getByRole('button', { name: 'Back to Tab' }) as HTMLButtonElement).disabled).toBe(false))
  await user.click(screen.getByRole('button', { name: 'Back to Tab' }))
  expect(screen.getByText('Tab destination')).toBeTruthy()
})

it('does not navigate back to a new bill when a scan finishes after leaving the workspace', async () => {
  vi.spyOn(api, 'createSession').mockResolvedValue(detail.session)
  vi.spyOn(api, 'uploadReceipt').mockResolvedValue(undefined)
  vi.spyOn(api, 'getSession').mockResolvedValue(detail)
  let finish!: (result: { items: [] }) => void
  vi.spyOn(api, 'extract').mockReturnValue(new Promise((resolve) => { finish = resolve }))
  const user = mountNew()
  await user.upload(document.querySelector('input[type=file]') as HTMLInputElement, new File(['fake'], 'receipt.jpg', { type: 'image/jpeg' }))
  await waitFor(() => expect(api.extract).toHaveBeenCalledTimes(1))
  act(() => user.location.navigate('/history'))
  await act(async () => { finish({ items: [] }) })
  expect(screen.getByText('History destination')).toBeTruthy()
})
