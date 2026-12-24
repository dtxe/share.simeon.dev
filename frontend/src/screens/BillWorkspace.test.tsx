import { expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Route, Router, Switch } from 'wouter'
import userEvent from '@testing-library/user-event'
import { memoryLocation } from 'wouter/memory-location'
import { api, ApiError, type SessionDetail, type TabDetail } from '../lib/api'
import { advanceIdentity } from '../lib/identity'
import BillWorkspace from './BillWorkspace'

vi.mock('../components/AppHeader', () => ({ AppHeader: () => null }))
vi.mock('../lib/image', () => ({ toUploadableImage: async (file: File) => file }))

const detail: SessionDetail = {
  session: { billRevision: '1', id: 'test', title: 'Example', restaurantName: null, billDate: null, subtotalCents: 100,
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

it('waits for the saved bill revision before allowing another assignment', async () => {
  const user = userEvent.setup()
  let save!: () => void
  let refresh!: (bill: SessionDetail) => void
  const update = vi.spyOn(api, 'upsertPortion').mockReturnValue(new Promise<void>(resolve => { save = resolve }))
  const split = vi.spyOn(api, 'splitEvenly').mockResolvedValue(undefined)
  mount(detail)
  await user.click(await screen.findByRole('button', { name: /^Food/ }))
  const increase = screen.getByRole('button', { name: "Increase Alex's shares of Food" })
  const evenly = screen.getByRole('button', { name: 'Assign to Alex' })
  vi.mocked(api.getSession).mockReturnValue(new Promise(resolve => { refresh = resolve }))
  await user.click(increase)
  expect(update).toHaveBeenCalledWith('food', 'alex', 2, '1')
  await user.click(increase)
  expect(update).toHaveBeenCalledTimes(1)
  await act(async () => save())
  await waitFor(() => expect(api.getSession).toHaveBeenCalledTimes(2))
  await user.click(evenly)
  expect(split).not.toHaveBeenCalled()
  await act(async () => refresh({
    ...detail, session: { ...detail.session, billRevision: '2' },
    portions: [{ ...detail.portions[0], shares: 2 }],
  }))
  await waitFor(() => expect(increase.matches(':disabled')).toBe(false))
  await user.click(increase)
  expect(update).toHaveBeenLastCalledWith('food', 'alex', 3, '2')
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
  vi.spyOn(api, 'uploadReceipt').mockReturnValue(new Promise(resolve => { finishUpload = () => resolve('2') }))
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
  vi.spyOn(api, 'uploadReceipt').mockResolvedValue('2')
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
    id: '11111111-1111-4111-8111-111111111111', title: 'Weekend', notes: null, revision: 'r1', createdAt: '', updatedAt: '', shareLinkExists: false, shareUrl: null, payments: [],
    bills: [{ id: 'test', title: 'Example', payerId: null, billDate: null, subtotalCents: 100, totalPaidCents: 100, allocatedCents: 100, allocationGapCents: 0, unassignedDishCount: 0, missingTotal: false }],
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
  await waitFor(() => expect(update).toHaveBeenCalledExactlyOnceWith('test', { totalPaidCents: 200, billRevision: '1' }))
  expect((screen.getByRole('button', { name: 'Saving changes…' }) as HTMLButtonElement).disabled).toBe(true)
  await act(async () => { finish() })
  await waitFor(() => expect((screen.getByRole('button', { name: 'Back to Tab' }) as HTMLButtonElement).disabled).toBe(false))
  await user.click(screen.getByRole('button', { name: 'Back to Tab' }))
  expect(screen.getByText('Tab destination')).toBeTruthy()
})

it('does not navigate back to a new bill when a scan finishes after leaving the workspace', async () => {
  vi.spyOn(api, 'createSession').mockResolvedValue(detail.session)
  vi.spyOn(api, 'uploadReceipt').mockResolvedValue('2')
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

function removedDetail(): SessionDetail {
  return {
    ...detail, session: { ...detail.session, subtotalCents: 0 }, dishes: [], portions: [],
    recentlyRemoved: [{
      deletionId: 'deleted', dishId: 'food', name: 'Food', unitPriceCents: 100, quantity: 1,
      expiresAt: new Date(Date.now() + 300_000).toISOString(),
    }],
  }
}

async function openItems() {
  await screen.findByRole('heading', { name: 'Example' })
  const user = userEvent.setup()
  const button = await screen.findByRole('button', { name: /Receipt & items/ })
  if (button.getAttribute('aria-expanded') === 'false') await user.click(button)
  return user
}

it('recovers a last-item delete after a lost response, keeps drafts and waits for restore', async () => {
  const client = mount(detail)
  const user = await openItems()
  client.setQueryData(['breakdown', 'test'], {})
  client.setQueryData(['myBills'], [])
  client.setQueryData(['tabs', 'tab'], {})
  await user.type(screen.getByLabelText('Item name'), 'Unsaved')
  vi.mocked(api.getSession).mockResolvedValue(removedDetail())
  vi.spyOn(api, 'deleteDish').mockRejectedValue(new Error('Lost response'))
  await user.click(screen.getByRole('button', { name: 'Remove Food' }))
  await screen.findByText('Removed Food')
  expect(screen.queryByLabelText('Price for Food')).toBeNull()
  expect(screen.queryByRole('alert')).toBeNull()
  for (const key of [['breakdown', 'test'], ['myBills'], ['tabs', 'tab']]) {
    expect(client.getQueryState(key)?.isInvalidated).toBe(true)
  }
  let finish!: () => void
  const restore = vi.spyOn(api, 'restoreDish').mockReturnValue(new Promise<void>(resolve => { finish = resolve }))
  vi.mocked(api.getSession).mockResolvedValue(detail)
  const button = screen.getByText('Removed Food').parentElement!.querySelector('button')!
  await user.dblClick(button)
  expect(restore).toHaveBeenCalledExactlyOnceWith('test', 'deleted')
  expect(button.disabled).toBe(true)
  await act(async () => finish())
  await screen.findByLabelText('Price for Food')
  expect(screen.getByText('Restored Food.')).toBeTruthy()
  expect(screen.queryByText(/Recently removed/)).toBeNull()
  expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe('Unsaved')
})

it('waits for a blur save before deleting and prevents review during deletion', async () => {
  const client = mount(detail)
  const user = await openItems()
  let finish!: () => void
  const save = vi.spyOn(api, 'updateDish').mockReturnValue(new Promise<{ editId: string }>(resolve => { finish = () => resolve({ editId: 'edit' }) }))
  const remove = vi.spyOn(api, 'deleteDish').mockImplementation(async () => {
    vi.mocked(api.getSession).mockResolvedValue(removedDetail())
  })
  const price = screen.getByLabelText('Price for Food')
  await user.clear(price)
  await user.type(price, '4.20')
  await user.click(screen.getByRole('button', { name: 'Remove Food' }))
  expect(save).toHaveBeenCalledExactlyOnceWith('food', { unitPriceCents: 420 }, '1')
  expect(remove).not.toHaveBeenCalled()
  expect((screen.getByRole('button', { name: 'Review split' }) as HTMLButtonElement).disabled).toBe(true)
  await act(async () => finish())
  await screen.findByText('Removed Food')
  expect(remove).toHaveBeenCalledExactlyOnceWith('food', '1')
  expect(client.getQueryData(['session', 'test'])).toMatchObject({ dishes: [] })
})

it('keeps a failed price edit and skips the deletion', async () => {
  mount(detail)
  const user = await openItems()
  const remove = vi.spyOn(api, 'deleteDish')
  vi.spyOn(api, 'updateDish').mockRejectedValue(new Error('Failed edit'))
  const price = screen.getByLabelText('Price for Food') as HTMLInputElement
  await user.clear(price)
  await user.type(price, '3.00')
  await user.click(screen.getByRole('button', { name: 'Remove Food' }))
  expect(await screen.findByRole('alert')).toHaveProperty('textContent', expect.stringMatching(/Could not save/))
  expect(price.value).toBe('3.00')
  expect(remove).not.toHaveBeenCalled()
  expect(screen.getByRole('button', { name: 'Review split' })).toHaveProperty('disabled', true)
  expect(screen.getByRole('button', { name: /Scan receipt/ })).toHaveProperty('disabled', true)
  await user.click(screen.getByRole('button', { name: 'Discard edit' }))
  expect(price.value).toBe('1.00')
  expect(screen.getByRole('button', { name: 'Review split' })).toHaveProperty('disabled', false)
})

it('restores an older deletion after reloading without showing a new quick notice', async () => {
  const removed = removedDetail()
  const older = { ...removed.recentlyRemoved![0], deletionId: 'older', dishId: 'tea', name: 'Tea' }
  mount({ ...removed, recentlyRemoved: [...removed.recentlyRemoved!, older] })
  const user = await openItems()
  const restore = vi.spyOn(api, 'restoreDish').mockResolvedValue(undefined)
  expect(screen.queryByText('Removed Food')).toBeNull()
  await user.click(await screen.findByText(/Recently removed · 2/))
  vi.mocked(api.getSession).mockResolvedValue(removed)
  await user.click(screen.getByRole('button', { name: /Undo removal of Tea/ }))
  await screen.findByText(/Recently removed · 1/)
  expect(restore).toHaveBeenCalledExactlyOnceWith('test', 'older')
})

it('keeps stale amounts out of review when reconciliation fails and supports refresh retry', async () => {
  mount(detail)
  const user = await openItems()
  vi.spyOn(api, 'deleteDish').mockResolvedValue(undefined)
  vi.mocked(api.getSession).mockRejectedValueOnce(new Error('offline')).mockResolvedValue(removedDetail())
  await user.click(screen.getByRole('button', { name: 'Remove Food' }))
  const retry = await screen.findByRole('button', { name: 'Retry' })
  expect((screen.getByRole('button', { name: 'Review split' }) as HTMLButtonElement).disabled).toBe(true)
  await user.click(retry)
  await screen.findByText(/Recently removed · 1/)
  expect(screen.queryByLabelText('Price for Food')).toBeNull()
})

it('returns keyboard focus to item entry when the last row disappears', async () => {
  mount(detail)
  const user = await openItems()
  vi.spyOn(api, 'deleteDish').mockResolvedValue(undefined)
  vi.mocked(api.getSession).mockResolvedValue(removedDetail())
  screen.getByRole('button', { name: 'Remove Food' }).focus()
  await user.keyboard('{Enter}')
  await screen.findByText('Removed Food')
  await waitFor(() => expect(document.activeElement).toBe(screen.getByLabelText('Item name')))
})

it('refetches after a restore conflict and removes the unavailable action', async () => {
  mount(removedDetail())
  const user = await openItems()
  vi.spyOn(api, 'restoreDish').mockRejectedValue(new ApiError(409, 'Expired'))
  vi.mocked(api.getSession).mockResolvedValue({ ...removedDetail(), recentlyRemoved: [] })
  await user.click(screen.getByText(/Recently removed/))
  await user.click(screen.getByRole('button', { name: /Undo removal of Food/ }))
  await screen.findByText('This item can no longer be restored.')
  expect(screen.queryByText(/Recently removed/)).toBeNull()
})

it('expires the recovery option on an open bill', async () => {
  const client = mount(detail)
  await openItems()
  vi.useFakeTimers()
  try {
    await act(async () => {
      client.setQueryData(['session', 'test'], removedDetail())
      await vi.advanceTimersByTimeAsync(1)
    })
    expect(screen.getByText(/Recently removed/)).toBeTruthy()
    await act(async () => { await vi.advanceTimersByTimeAsync(300_000) })
    expect(screen.queryByText(/Recently removed/)).toBeNull()
  } finally {
    vi.useRealTimers()
  }
})

it('does not continue a pending deletion under a new identity', async () => {
  mount(detail)
  const user = await openItems()
  let finish!: () => void
  vi.spyOn(api, 'updateDish').mockReturnValue(new Promise<{ editId: string }>(resolve => { finish = () => resolve({ editId: 'edit' }) }))
  const remove = vi.spyOn(api, 'deleteDish')
  await user.type(screen.getByLabelText('Name for Food'), ' for two')
  await user.click(screen.getByRole('button', { name: 'Remove Food' }))
  advanceIdentity()
  await act(async () => finish())
  expect(remove).not.toHaveBeenCalled()
  expect(screen.queryByText('Removed Food')).toBeNull()
})

it('pauses the quick undo timeout during interaction and leaves the longer recovery window open', async () => {
  mount(detail)
  await openItems()
  vi.spyOn(api, 'deleteDish').mockResolvedValue(undefined)
  vi.mocked(api.getSession).mockResolvedValue(removedDetail())
  vi.useFakeTimers()
  try {
    await act(async () => {
      fireEvent.click(screen.getByRole('button', { name: 'Remove Food' }))
      await vi.advanceTimersByTimeAsync(10)
    })
    const notice = screen.getByText('Removed Food')
    fireEvent.mouseEnter(notice)
    act(() => vi.advanceTimersByTime(12_000))
    expect(screen.getByText('Removed Food')).toBeTruthy()
    fireEvent.mouseLeave(notice)
    act(() => vi.advanceTimersByTime(10_000))
    expect(screen.queryByText('Removed Food')).toBeNull()
    expect(screen.getByText(/Recently removed/)).toBeTruthy()
  } finally {
    vi.useRealTimers()
  }
})

function editedDetail(): SessionDetail {
  return {
    ...detail,
    session: { ...detail.session, subtotalCents: 0 },
    dishes: [{ ...detail.dishes[0], unitPriceCents: 0 }],
    recentEdits: [{
      editId: 'free', dishId: 'food', name: 'Food', unitPriceCents: 0,
      previousUnitPriceCents: 100, previousName: null, expiresAt: new Date(Date.now() + 300_000).toISOString(),
    }],
  }
}

it('offers quick undo for a price edit, reconciles the row and preserves unsaved additions', async () => {
  const client = mount(detail)
  const user = await openItems()
  const price = screen.getByLabelText('Price for Food') as HTMLInputElement
  vi.spyOn(api, 'updateDish').mockResolvedValue({ editId: 'free' })
  vi.mocked(api.getSession).mockResolvedValue(editedDetail())
  await user.clear(price)
  await user.type(price, '0')
  await user.tab()
  await screen.findByText('Edited Food. Undo available.')
  expect(api.updateDish).toHaveBeenCalledExactlyOnceWith('food', { unitPriceCents: 0 }, '1')
  expect(price.value).toBe('0.00')
  await user.type(screen.getByLabelText('Item name'), 'Draft')
  client.setQueryData(['breakdown', 'test'], {})
  client.setQueryData(['tabs', 'tab'], {})
  vi.mocked(api.getSession).mockResolvedValue(detail)
  const undo = vi.spyOn(api, 'undoDishEdit').mockResolvedValue(undefined)
  const quick = screen.getByText('Edited Food. Undo available.').parentElement!
  const button = quick.querySelector('button[aria-label^="Undo edit"]')!
  expect(button.getAttribute('aria-label')).toContain('$1.00 → $0.00')
  await user.click(button)
  await screen.findByText('Undid edit to Food.')
  expect(undo).toHaveBeenCalledExactlyOnceWith('test', 'free')
  expect(price.value).toBe('1.00')
  expect((screen.getByLabelText('Item name') as HTMLInputElement).value).toBe('Draft')
  expect(client.getQueryState(['breakdown', 'test'])?.isInvalidated).toBe(true)
  expect(client.getQueryState(['tabs', 'tab'])?.isInvalidated).toBe(true)
  expect(screen.queryByText(/Recent edits/)).toBeNull()
})

it('undoes an earlier rename after reload without losing a later price edit', async () => {
  const edited = editedDetail()
  const priceEdit = edited.recentEdits![0]
  mount({
    ...edited,
    dishes: [{ ...edited.dishes[0], name: 'Soup' }],
    recentEdits: [
      { ...priceEdit, name: 'Soup' },
      { ...priceEdit, name: 'Soup', editId: 'rename', previousName: 'Food', previousUnitPriceCents: null },
    ],
  })
  const user = await openItems()
  const undo = vi.spyOn(api, 'undoDishEdit').mockResolvedValue(undefined)
  expect(screen.queryByText(/Undo available/)).toBeNull()
  await user.click(screen.getByText('Recent edits · 2'))
  vi.mocked(api.getSession).mockResolvedValue(edited)
  await user.click(screen.getByRole('button', { name: 'Undo edit to Food → Soup' }))
  await screen.findByText('Recent edits · 1')
  expect(undo).toHaveBeenCalledExactlyOnceWith('test', 'rename')
  expect((screen.getByLabelText('Name for Food') as HTMLInputElement).value).toBe('Food')
  expect((screen.getByLabelText('Price for Food') as HTMLInputElement).value).toBe('0.00')
})

it('refreshes a conflicting edit and blocks review until it knows the new amount', async () => {
  mount(editedDetail())
  const user = await openItems()
  await user.click(screen.getByText('Recent edits · 1'))
  vi.spyOn(api, 'undoDishEdit').mockRejectedValue(new ApiError(409, 'Stale edit'))
  let finish!: (value: SessionDetail) => void
  vi.mocked(api.getSession).mockReturnValue(new Promise(resolve => { finish = resolve }))
  await user.click(screen.getByRole('button', { name: /Undo edit to Food/ }))
  expect((screen.getByRole('button', { name: 'Review split' }) as HTMLButtonElement).disabled).toBe(true)
  await act(async () => finish({ ...detail, dishes: [{ ...detail.dishes[0], unitPriceCents: 275 }] }))
  await screen.findByText(/This edit can no longer be undone/)
  expect((screen.getByLabelText('Price for Food') as HTMLInputElement).value).toBe('2.75')
  expect(screen.queryByText(/Recent edits ·/)).toBeNull()
})

it('refreshes the photo and warns when a replacement leaves the old items behind', async () => {
  const session = { ...detail.session, hasReceipt: true, receiptVersion: '1' }
  const client = mount({ ...detail, session })
  await openItems()
  expect(screen.getByAltText('Receipt').getAttribute('src')).toBe(api.receiptUrl('test', '1'))
  act(() => {
    client.setQueryData(['session', 'test'], {
      ...detail, session: { ...session, billRevision: '3', receiptVersion: '2', itemsNeedReview: true },
    })
  })
  await screen.findByText('Provisional split')
  expect(screen.getByAltText('Receipt').getAttribute('src')).toBe(api.receiptUrl('test', '2'))
})
