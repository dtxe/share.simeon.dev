import { expect, it, vi } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { focusManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Route, Router } from 'wouter'
import { memoryLocation } from 'wouter/memory-location'
import { api, type SessionDetail } from '../lib/api'
import SettleScreen from './Settle'

vi.mock('../components/AppHeader', () => ({ AppHeader: () => null }))

const detail: SessionDetail = {
  session: { id: 'test', title: 'Example', restaurantName: null, billDate: null, subtotalCents: 3600,
    totalPaidCents: 4400, notes: null, hasReceipt: false, shareLinkExists: false,
    shareLinkAvailable: false, shareUrl: null, createdAt: '2026-11-09', updatedAt: '2026-11-09' },
  people: [{ id: 'alex', sessionId: 'test', name: 'Alex', sortOrder: 0 }],
  dishes: [{ id: 'food', sessionId: 'test', name: 'Food', unitPriceCents: 3600, sortOrder: 0, source: 'manual' }],
  portions: [],
}
function mount() {
  const { hook } = memoryLocation({ path: '/bill/test/settle' })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><Router hook={hook}><Route path="/bill/:id/settle"><SettleScreen /></Route></Router></QueryClientProvider>)
}

it('labels direct incomplete previews and disables publication', async () => {
  vi.spyOn(api, 'getSession').mockResolvedValue(detail)
  vi.spyOn(api, 'getBreakdown').mockResolvedValue({ session: detail.session, result: {
    subtotalCents: 3600, people: [{ personId: 'alex', owedCents: 2200 }], unassignedDishIds: ['other'],
  } })
  const create = vi.spyOn(api, 'createShare').mockResolvedValue({ viewToken: null, shareUrl: null, shareLinkAvailable: false, shareLinkExists: false })
  mount()
  expect(await screen.findByText('Unallocated: $22.00')).toBeTruthy()
  const button = screen.getByRole('button', { name: 'Create share link' }) as HTMLButtonElement
  expect(button.disabled).toBe(true)
  button.click()
  expect(create).not.toHaveBeenCalled()
})

it('does not render uncalculated zero amounts as final', async () => {
  vi.spyOn(api, 'getSession').mockResolvedValue(detail)
  vi.spyOn(api, 'getBreakdown').mockReturnValue(new Promise(() => {}))
  mount()
  await waitFor(() => expect(screen.getByText('Calculating split…')).toBeTruthy())
  expect(screen.queryByText('$0.00')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Create share link' })).toBeNull()
})

it('enables sharing for a complete reconciled result', async () => {
  vi.spyOn(api, 'getSession').mockResolvedValue(detail)
  vi.spyOn(api, 'getBreakdown').mockResolvedValue({ session: detail.session, result: {
    subtotalCents: 3600, people: [{ personId: 'alex', owedCents: 4400 }], unassignedDishIds: [],
  } })
  mount()
  const button = await screen.findByRole('button', { name: 'Create share link' }) as HTMLButtonElement
  await waitFor(() => expect(button.disabled).toBe(false))
})

function liveBill(session: SessionDetail['session']) {
  const get = vi.spyOn(api, 'getSession').mockResolvedValue({ ...detail, session })
  vi.spyOn(api, 'getBreakdown').mockResolvedValue({ session, result: {
    subtotalCents: 3600, people: [{ personId: 'alex', owedCents: 4400 }], unassignedDishIds: [],
  } })
  const update = vi.spyOn(api, 'updateSession').mockResolvedValue(undefined)
  mount()
  return { user: userEvent.setup(), get, update }
}

it('updates clean fields on focus, but preserves a dirty bill name until explicit review', async () => {
  const session = { ...detail.session, billRevision: '1' }
  const { get, update, user } = liveBill(session)
  const title = await screen.findByLabelText('Bill name')
  await user.clear(title)
  await user.type(title, 'My name')
  get.mockResolvedValue({ ...detail, session: { ...session, title: 'Other name', notes: 'Other notes', billRevision: '2' } })
  await act(async () => {
    focusManager.setFocused(false)
    focusManager.setFocused(true)
    focusManager.setFocused(undefined)
  })
  expect(await screen.findByDisplayValue('Other notes')).toBeTruthy()
  expect(title).toHaveProperty('value', 'My name')
  expect(screen.getByRole('alert').textContent).toContain('Other name')
  await user.tab()
  expect(update).not.toHaveBeenCalled()
  await user.click(screen.getByText('Use saved value'))
  expect(title).toHaveProperty('value', 'Other name')
  expect(update).not.toHaveBeenCalled()
})

it('refreshes after a rejected note save, then retries only on the reviewed revision', async () => {
  const session = { ...detail.session, billRevision: '7' }
  const { get, update, user } = liveBill(session)
  const notes = await screen.findByLabelText('Notes')
  await user.type(notes, 'My note')
  const latest = { ...session, notes: 'Saved elsewhere', billRevision: '8' }
  get.mockResolvedValue({ ...detail, session: latest })
  update.mockRejectedValueOnce(Object.assign(new Error('Bill changed'), { status: 409 }))
  await user.tab()
  expect(await screen.findByText('Saved elsewhere')).toBeTruthy()
  expect(update).toHaveBeenCalledWith('test', { billRevision: '7', notes: 'My note' })
  expect(notes).toHaveProperty('value', 'My note')
  const create = vi.spyOn(api, 'createShare')
  await user.click(screen.getByText('Create share link'))
  expect(create).not.toHaveBeenCalled()
  expect(update).toHaveBeenCalledTimes(1)
  get.mockResolvedValue({ ...detail, session: { ...latest, notes: 'My note', billRevision: '9' } })
  await user.click(screen.getByText('Save my draft'))
  await waitFor(() => expect(screen.queryByText('Save my draft')).toBeNull())
  expect(update).toHaveBeenLastCalledWith('test', { billRevision: '8', notes: 'My note' })
  expect(update).toHaveBeenCalledTimes(2)
  expect(notes).toHaveProperty('value', 'My note')
})

it('uses the displayed revision when naming an untitled bill', async () => {
  const { update } = liveBill({ ...detail.session, title: null, restaurantName: 'Cafe', billRevision: '5' })
  await waitFor(() => expect(update).toHaveBeenCalledWith('test', { title: 'Cafe', billRevision: '5' }))
  expect(update).toHaveBeenCalledTimes(1)
})

it.each([{ itemsNeedReview: true }, { totalNeedsReview: true }, { totalSource: 'derived' as const }])(
  'marks a balanced split as provisional for %o', async flags => {
    liveBill({ ...detail.session, ...flags })
    expect(await screen.findByText('These amounts are provisional.')).toBeTruthy()
  },
)
