import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { api, ApiError, type TabDetail } from '../../lib/api'
import { TabSummary } from './TabSummary'

vi.mock('../../components/AppHeader', () => ({ AppHeader: () => null }))

// Vaul captures the pointer on press. jsdom has no pointer capture API.
HTMLElement.prototype.setPointerCapture = vi.fn()

const tab: TabDetail = {
  id: 'weekend', title: 'Weekend', notes: null, revision: 'r1', createdAt: '', updatedAt: '',
  shareLinkExists: false, shareUrl: null, billPeople: [], suggestedPeople: [], payments: [],
  bills: [{ id: 'b', title: 'Lunch', billDate: null, payerId: 'a', subtotalCents: 2002, totalPaidCents: 2002,
    allocatedCents: 2002, allocationGapCents: 0, unassignedDishCount: 0, missingTotal: false }],
  people: [
    { id: 'a', name: 'Alice', balanceCents: 1001, owedCents: 1001, contributions: [{ billId: 'b', owedCents: 1001 }] },
    { id: 'b', name: 'Bob', balanceCents: -1001, owedCents: 1001, contributions: [{ billId: 'b', owedCents: 1001 }] },
  ],
  totals: { subtotalCents: 2002, knownTotalPaidCents: 2002, allocatedCents: 2002, mappedCents: 2002, pendingCents: 0,
    allocationGapCents: 0, missingTotalCount: 0, unassignedDishCount: 0, pendingPeopleCount: 0, complete: true },
}

function mount(initial: TabDetail) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  let data = initial
  vi.spyOn(api, 'getMyBills').mockResolvedValue([])
  vi.spyOn(api, 'getTab').mockImplementation(async () => data)
  const update = vi.spyOn(api, 'updateTab')
  function respond(next: TabDetail) {
    update.mockImplementationOnce(async () => { data = next; return next })
  }
  render(<QueryClientProvider client={client}><TabSummary id={initial.id} /></QueryClientProvider>)
  return { user: userEvent.setup(), respond, update }
}

it('sets and clears a payer without displaying balances for an unknown payer', async () => {
  const unset = { ...tab, bills: [{ ...tab.bills[0], payerId: null }], people: tab.people.map(p => ({ ...p, balanceCents: null })) }
  const { user, respond, update } = mount(unset)
  const select = await screen.findByRole('combobox', { name: 'Who paid for Lunch?' })
  expect(screen.queryByText('Balances')).toBeNull()
  respond({ ...tab, revision: 'r2' })
  await user.selectOptions(select, 'a')
  await screen.findByText('Balances')
  expect(update).toHaveBeenCalledWith(tab.id, { revision: 'r1', payer: { billId: 'b', personId: 'a' } })
  respond({ ...unset, revision: 'r3' })
  await user.selectOptions(select, '')
  await waitFor(() => expect(screen.queryByText('Balances')).toBeNull())
  expect(update).toHaveBeenLastCalledWith(tab.id, { revision: 'r2', payer: { billId: 'b', personId: '' } })
})

it('logs a partial payment in cents, resets on reopen and confirms removal', async () => {
  const { user, respond, update } = mount(tab)
  await user.click(await screen.findByRole('button', { name: 'Record payment' }))
  const form = within(await screen.findByRole('dialog'))
  expect(form.queryByText(/Log money already sent|Only you can see the payment history|Shared balances update automatically/)).toBeNull()
  expect(form.getByLabelText('From')).toHaveProperty('value', 'b')
  expect(form.getByLabelText('To')).toHaveProperty('value', 'a')
  const amount = form.getByLabelText('Amount in USD')
  const save = form.getByRole('button', { name: 'Save payment' })
  for (const invalid of ['0', '-1', '1.234']) {
    await user.clear(amount)
    await user.type(amount, invalid)
    expect(save).toHaveProperty('disabled', true)
  }
  await user.clear(amount)
  await user.type(amount, '4.07')
  const payment = { fromId: 'b', toId: 'a', amountCents: 407 }
  respond({ ...tab, revision: 'r2', payments: [{ ...payment, id: 'p', createdAt: '2026-11-09' }],
    people: tab.people.map(p => ({ ...p, balanceCents: p.id === 'a' ? 594 : -594 })) })
  await user.click(save)
  await screen.findByText('Payment history')
  expect(update).toHaveBeenCalledWith(tab.id, { revision: 'r1', payment })
  await user.click(screen.getByRole('button', { name: 'Record payment' }))
  const reopened = within(await screen.findByRole('dialog'))
  expect(reopened.getByLabelText('Amount in USD')).toHaveProperty('value', '')
  await user.click(reopened.getByRole('button', { name: /Use .* remaining/ }))
  expect(reopened.getByLabelText('Amount in USD')).toHaveProperty('value', '5.94')
  await user.click(reopened.getByText('Cancel'))
  await user.click(screen.getByText('Payment history'))
  const remove = screen.getByRole('button', { name: /Remove payment/ })
  vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  await user.click(remove)
  expect(update).toHaveBeenCalledTimes(1)
  respond({ ...tab, revision: 'r3' })
  await user.click(remove)
  await waitFor(() => expect(screen.queryByText('Payment history')).toBeNull())
  expect(update).toHaveBeenLastCalledWith(tab.id, { revision: 'r2', removePaymentId: 'p' })
})

it('keeps a stale payment visible but prevents replay against a newer revision', async () => {
  const { user, update } = mount(tab)
  update.mockRejectedValueOnce(new ApiError(409, 'stale revision'))
  await user.click(await screen.findByRole('button', { name: 'Record payment' }))
  await user.type(screen.getByLabelText('Amount in USD'), '1.00')
  const save = screen.getByRole('button', { name: 'Save payment' })
  await user.click(save)
  await screen.findByRole('alert')
  expect(save).toHaveProperty('disabled', true)
  expect(screen.getByLabelText('Amount in USD')).toHaveProperty('value', '1.00')
})
