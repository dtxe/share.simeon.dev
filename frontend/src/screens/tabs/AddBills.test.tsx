import { expect, it, vi } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Router } from 'wouter'
import { memoryLocation } from 'wouter/memory-location'
import App from '../../App'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { api, ApiError, type SessionSummary, type TabDetail } from '../../lib/api'
import { TabSummary } from './TabSummary'

vi.mock('../../components/AppHeader', () => ({ AppHeader: () => null }))

const coffee = { id: 'c', title: 'Coffee', totalPaidCents: 900, billDate: '2026-12-01' }
const lunch = { ...coffee, id: 'l', title: 'Lunch' }
const dinner = { ...coffee, id: 'd', title: 'Dinner' }
const original: TabDetail = {
  createdAt: '', updatedAt: '', shareUrl: null, payments: [],
  id: 'tab', title: 'Weekend', notes: 'Keep this note', revision: 'r1', shareLinkExists: true,
  bills: [{ ...coffee, payerId: null, subtotalCents: 900, allocatedCents: 900, missingTotal: false, allocationGapCents: 0, unassignedDishCount: 0 }],
  totals: { subtotalCents: 900, knownTotalPaidCents: 900, allocatedCents: 900, mappedCents: 900, pendingCents: 0,
    allocationGapCents: 0, missingTotalCount: 0, unassignedDishCount: 0, pendingPeopleCount: 0, complete: true }, people: [], billPeople: [], suggestedPeople: [],
}

const button = (name: string) => screen.findByRole('button', { name })

function mount(tab = original) {
  const user = userEvent.setup()
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  vi.spyOn(api, 'getMyBills').mockResolvedValue([coffee, lunch, dinner] as SessionSummary[])
  const get = vi.spyOn(api, 'getTab').mockResolvedValue(tab)
  const update = vi.spyOn(api, 'updateTab').mockResolvedValue(tab)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><TabSummary id="tab" /></QueryClientProvider>)
  return { user, get, update }
}

it('adds only new bills without opening metadata fields or overwriting concurrent additions', async () => {
  const { user, get, update } = mount({ ...original, editUrl: '/edit/example' })
  await user.click(await button('Add bills'))
  expect(await screen.findByText(/Add bills to Weekend/)).toBe(document.activeElement)
  expect(screen.queryByRole('textbox')).toBeNull()
  expect(screen.queryByRole('checkbox', { name: /Coffee/ })).toBeNull()
  expect(screen.getByText(/receipt photos/)).toBeTruthy()
  expect(screen.getByText(/change the original bills/)).toBeTruthy()
  await user.click(await screen.findByRole('checkbox', { name: /Lunch/ }))
  expect(await button('Start a bill')).toHaveProperty('disabled', true)
  update.mockRejectedValueOnce(new ApiError(409, 'Tab changed'))
  get.mockResolvedValue({ ...original, revision: 'r2', bills: [...original.bills, { ...original.bills[0], ...dinner }] })
  await user.click(await button('Add 1 bill'))
  await screen.findByText(/Review the selection/)
  expect(update).toHaveBeenCalledExactlyOnceWith('tab', { revision: 'r1', billIds: ['c', 'l'] })
  expect(screen.queryByText('Dinner')).toBeNull()
  expect(screen.getByRole('checkbox', { name: /Lunch/ })).toHaveProperty('checked', true)
  await user.click(await button('Add 1 bill'))
  await screen.findByText('1 bill added.')
  expect(update).toHaveBeenLastCalledWith('tab', { revision: 'r2', billIds: ['c', 'd', 'l'] })
})

it('allows cancelling additions to an empty saved Tab without saving', async () => {
  const { user, update } = mount({ ...original, bills: [] })
  await user.click(await button('Add bills'))
  await user.click(await screen.findByRole('checkbox', { name: /Coffee/ }))
  await user.click(await button('Cancel'))
  await screen.findByText('This Tab has no bills yet')
  expect(update).not.toHaveBeenCalled()
})

it('starts a bill in the chosen Tab with editable people and a separate item draft', async () => {
  const id = '33333333-3333-4333-8333-333333333333'
  const person = { id: 'p', name: 'Sam', contributions: [{ billId: coffee.id, owedCents: 900 }], balanceCents: null, owedCents: 900 }
  const tab = { ...original, id, people: [person, { ...person, id: 'old', name: 'Inactive', contributions: [] }] }
  const user = userEvent.setup()
  const location = memoryLocation({ path: `/tab/${id}`, record: true })
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const draft = { name: 'Private item', priceDollars: '4' }
  client.setQueryData(['itemDraft', 'new'], draft)
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  vi.spyOn(api, 'getMyBills').mockResolvedValue([coffee, lunch] as SessionSummary[])
  const get = vi.spyOn(api, 'getTab').mockResolvedValue(tab)
  const standalone = vi.spyOn(api, 'createSession')
  const create = vi.spyOn(api, 'createTabBill').mockImplementation(async () => {
    get.mockResolvedValue({ ...tab, bills: [...tab.bills, { ...tab.bills[0], id: 'new-bill' }] })
    return { id: 'new-bill' }
  })
  const remove = vi.spyOn(api, 'deletePerson').mockResolvedValue(undefined)
  vi.spyOn(api, 'getSession').mockImplementation(async () => ({
    session: { ...coffee, id: 'new-bill', billRevision: '2' } as SessionSummary,
    people: remove.mock.calls.length ? [] : [{ id: 'copy', sessionId: 'new-bill', name: 'Sam', sortOrder: 0 }],
    dishes: [], portions: [],
  }))
  render(<QueryClientProvider client={client}><Router hook={location.hook}><App /></Router></QueryClientProvider>)
  await user.click(await button('Add bills'))
  await user.click(await button('Start a bill'))
  expect(await screen.findByLabelText('Item name')).toHaveProperty('value', '')
  expect(screen.getByText(/receipt photos/)).toBeTruthy()
  await user.click(await screen.findByRole('button', { name: /Who's in.*1 person from Tab/ }))
  expect(screen.getByText('Sam')).toBeTruthy()
  expect(screen.queryByText('Inactive')).toBeNull()
  expect(create).not.toHaveBeenCalled()
  await user.click(await button('Save bill and edit people'))
  await user.click(await button('Remove Sam'))
  expect(remove).toHaveBeenCalledExactlyOnceWith('copy', '2')
  expect(create).toHaveBeenCalledExactlyOnceWith(id)
  expect(standalone).not.toHaveBeenCalled()
  expect(client.getQueryData(['itemDraft', 'new'])).toEqual(draft)
  await screen.findByRole('button', { name: 'Add everyone' })
  await user.click(await button('Back to Tab'))
  expect(location.history.at(-1)).toBe(`/tab/${id}`)
})

it('keeps a typed name as confirmed people arrive and recovers from a rejected save', async () => {
  const id = '33333333-3333-4333-8333-333333333333'
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const user = userEvent.setup()
  const location = memoryLocation({ path: `/tab/${id}/new` })
  const get = vi.spyOn(api, 'getTab').mockResolvedValue({ ...original, id })
  vi.spyOn(api, 'createTabBill').mockRejectedValue(new ApiError(409, 'This Tab already has 50 bills.'))
  render(<QueryClientProvider client={client}><Router hook={location.hook}><App /></Router></QueryClientProvider>)
  await user.click(await button("Who's in"))
  const input = screen.getByPlaceholderText('One name per line')
  await user.type(input, 'Taylor')
  get.mockRejectedValueOnce(new Error('Offline'))
  await act(() => client.invalidateQueries({ queryKey: ['tabs', id] }))
  await screen.findByText('Could not refresh the bill.')
  expect(input.matches(':disabled')).toBe(true)
  get.mockResolvedValue({ ...original, id, people: [
    { id: 'a', name: 'Sam', contributions: [{ billId: 'c', owedCents: 0 }], balanceCents: null, owedCents: 0 },
    { id: 'b', name: 'Sam', contributions: [{ billId: 'c', owedCents: 0 }], balanceCents: null, owedCents: 0 },
  ] })
  await user.click(await button('Retry'))
  expect(await screen.findByText('Sam · Coffee · #2')).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Save bill and edit people' })).toBeNull()
  await user.click(await button('Add everyone'))
  await screen.findByText('This Tab already has 50 bills.')
  expect(input).toHaveProperty('value', 'Taylor')
  expect(await button('Add everyone')).toHaveProperty('disabled', false)
})
