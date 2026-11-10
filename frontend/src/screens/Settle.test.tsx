import { expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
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
