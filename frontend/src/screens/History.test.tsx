import { expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Router, Route, Switch } from 'wouter'
import { memoryLocation } from 'wouter/memory-location'
import { api, type SessionSummary, type TabDetail } from '../lib/api'
import HistoryScreen from './History'
import BillWorkspace from './BillWorkspace'
import SettleScreen from './Settle'
import { BillPicker } from './tabs/BillPicker'

vi.mock('../components/AppHeader', () => ({ AppHeader: () => null }))
vi.mock('../components/ProfileDrawer', () => ({ ProfileDrawer: () => null }))

const coffee: SessionSummary = { id: 'coffee', title: 'Coffee', totalPaidCents: 750, subtotalCents: 750, restaurantName: null, notes: null, hasReceipt: false, billDate: '2026-11-01', createdAt: '', updatedAt: '', shareUrl: null, shareLinkAvailable: false, shareLinkExists: false }
const dinner = { ...coffee, id: 'dinner', title: 'Dinner' }
const button = (name: string) => screen.findByRole('button', { name })
const check = (name: RegExp) => screen.findByRole('checkbox', { name })

function mount(path: string, bills = [coffee, dinner], saved = false) {
  const location = memoryLocation({ path, record: true })
  vi.spyOn(api, 'getMe').mockResolvedValue({ email: null, hasEmail: false, hasBills: bills.length > 0, hasPasskey: false, passkeysEnabled: false, emailLinksEnabled: false })
  vi.spyOn(api, 'getMyBills').mockResolvedValue(bills)
  vi.spyOn(api, 'getTabs').mockResolvedValue(saved ? [{ id: 'trip', title: 'Trip', billCount: 1, createdAt: '', updatedAt: '' }] : [])
  vi.spyOn(api, 'getSession').mockResolvedValue({ session: dinner, people: [], portions: [], dishes: [] })
  vi.spyOn(api, 'getBreakdown').mockResolvedValue({ session: dinner, result: { subtotalCents: 750, people: [], unassignedDishIds: [] } })
  const create = vi.spyOn(api, 'createTab').mockResolvedValue({ id: 'created', billPeople: [{}] } as TabDetail)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><Router hook={location.hook}><Switch>
    <Route path="/">{() => <BillWorkspace />}</Route>
    <Route path="/history" component={HistoryScreen} />
    <Route path="/bill/:id/settle" component={SettleScreen} />
    <Route path="/tab/:id/people">People review</Route>
    <Route path="/tab/:id">Tab summary</Route>
  </Switch></Router></QueryClientProvider>)
  return { user: userEvent.setup(), create }
}

it.each([0, 1, 2])('keeps History in browse mode with %i bills', async count => {
  mount('/history', [{ ...coffee, totalPaidCents: null }, dinner].slice(0, count))
  await button(['Start a bill', 'Start a Tab', 'Combine bills into a Tab'][count])
  if (count) expect(screen.getByText('No total')).toBeTruthy()
  if (count < 2) expect(screen.queryByText('Combine bills into a Tab')).toBeNull()
  if (count === 1) expect(screen.queryByText('Total paid')).toBeNull()
  expect(screen.queryByLabelText('Tab title')).toBeNull()
  expect(screen.queryByRole('checkbox')).toBeNull()
  expect(screen.queryByText(/selected/)).toBeNull()
})

it('creates a one-bill Tab from the empty Tabs view and keeps the title through reselection', async () => {
  const { user, create } = mount('/history?view=tabs', [coffee])
  await screen.findByText(/Start with one bill/)
  await user.click(await button('New Tab'))
  expect(document.activeElement?.textContent).toBe('Bills for your Tab')
  expect(await button('Name Tab')).toHaveProperty('disabled', true)
  await user.tab()
  expect(document.activeElement).toBe(await check(/Coffee/))
  await user.keyboard(' ')
  expect(screen.getByRole('status').textContent).toContain('1 bill selected')
  await user.click(await button('Name Tab'))
  expect(screen.getByText('Coffee')).toBeTruthy()
  await user.type(screen.getByLabelText('Tab title'), 'Trip')
  await user.click(await button('Back to bills'))
  expect(await check(/Coffee/)).toHaveProperty('checked', true)
  await user.click(await button('Name Tab'))
  expect(screen.getByLabelText('Tab title')).toHaveProperty('value', 'Trip')
  await user.keyboard('{Enter}')
  await screen.findByText('People review')
  expect(create).toHaveBeenCalledExactlyOnceWith('Trip', ['coffee'])
})

it('returns to saved Tabs on cancel and does not carry the selection into Bills', async () => {
  const { user } = mount('/history?view=tabs', [coffee, dinner], true)
  await screen.findByText('Trip')
  await user.click(await button('New Tab'))
  await user.click(await check(/Coffee/))
  await user.click(await button('Cancel'))
  await screen.findByText('Trip')
  await user.click(await button('Bills'))
  await user.click(await button('Combine bills into a Tab'))
  expect(await check(/Coffee/)).toHaveProperty('checked', false)
})

it('preselects the reviewed bill and returns to its split on cancel', async () => {
  const { user } = mount('/bill/dinner/settle')
  await user.click(await button('Start a Tab with this bill'))
  expect(await check(/Dinner/)).toHaveProperty('checked', true)
  expect(await check(/Coffee/)).toHaveProperty('checked', false)
  await user.click(await button('Cancel'))
  await button('Start a Tab with this bill')
})

it('offers the home shortcut only before item entry and skips an empty people review', async () => {
  const { user, create } = mount('/', [coffee])
  create.mockResolvedValue({ id: 'empty', billPeople: [] } as unknown as TabDetail)
  await button('New Tab')
  expect(api.getMyBills).not.toHaveBeenCalled()
  await user.type(screen.getByLabelText('Item name'), 'Tea')
  expect(screen.queryByText('New Tab')).toBeNull()
  await user.clear(screen.getByLabelText('Item name'))
  await user.click(await button('New Tab'))
  await user.click(await check(/Coffee/))
  await user.click(await button('Name Tab'))
  await user.type(screen.getByLabelText('Tab title'), 'Trip{Enter}')
  await screen.findByText('Tab summary')
})

it('guides an owner without bills to start a bill', async () => {
  const { user } = mount('/history?view=tabs', [])
  await user.click(await button('Start a bill'))
  await screen.findByLabelText('Item name')
  await waitFor(() => expect(screen.queryByText('New Tab')).toBeNull())
})

it('explains the 50 bill limit and still allows deselecting', async () => {
  const bills = Array.from({ length: 51 }, (_, i) => ({ ...coffee, id: String(i) }))
  const change = vi.fn()
  render(<BillPicker bills={bills} selected={bills.slice(0, 50).map(b => b.id)} onChange={change} onContinue={vi.fn()} onCancel={vi.fn()} />)
  expect(screen.getByRole('status').textContent).toContain('Limit of 50')
  const rows = screen.getAllByRole('checkbox')
  expect(rows[50]).toHaveProperty('disabled', true)
  await userEvent.click(rows[0])
  expect(change.mock.calls[0][0]).toHaveLength(49)
})
