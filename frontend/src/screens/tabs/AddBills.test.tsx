import { expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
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
