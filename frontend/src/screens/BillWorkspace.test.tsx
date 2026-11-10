import { expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Route, Router } from 'wouter'
import { memoryLocation } from 'wouter/memory-location'
import { api, type SessionDetail } from '../lib/api'
import BillWorkspace from './BillWorkspace'

vi.mock('../components/AppHeader', () => ({ AppHeader: () => null }))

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
}

it('opens assignment when an existing complete bill hydrates', async () => {
  mount(detail)
  await waitFor(() => expect(screen.getByRole('button', { name: 'Divvy up' }).getAttribute('aria-expanded')).toBe('true'))
  expect(screen.getByRole('button', { name: /Receipt & items/ }).getAttribute('aria-expanded')).toBe('false')
})
it('opens the first incomplete section rather than treating hydration as user completion', async () => {
  mount({ ...detail, session: { ...detail.session, totalPaidCents: null } })
  await waitFor(() => expect(screen.getByRole('button', { name: 'Total paid' }).getAttribute('aria-expanded')).toBe('true'))
  expect(screen.getByRole('button', { name: /Receipt & items/ }).getAttribute('aria-expanded')).toBe('false')
})
