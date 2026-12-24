import { expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Router } from 'wouter'
import { memoryLocation } from 'wouter/memory-location'
import App from '../../App'
import { guestApi } from '../../lib/api'

const prefix = '/api/tab-edit/te_invite'
const tab = {
  id: 'trip', title: 'Trip', notes: null, revision: 'v1', bills: [], people: [], billPeople: [], suggestedPeople: [], paymentHistory: [],
  totals: { pendingPeopleCount: 0, allocatedCents: 0, allocationGapCents: 0, pendingCents: 0, knownTotalPaidCents: 0 },
}
const bill = { id: 'one', title: 'Lunch', subtotalCents: 0, totalPaidCents: null, missingTotal: true, allocationGapCents: 0, unassignedDishCount: 0 }

it.each(['/t/tv_invite', '/edit/te_invite'])('shows read-only payment history on %s even without bills or balances', async path => {
  const payment = { fromName: 'Bob', toName: 'Alice', amountCents: 407, createdAt: '2026-11-09T14:45:00Z' }
  vi.spyOn(window, 'fetch').mockImplementation(async () => Response.json({ ...tab, paymentHistory: [payment] }))
  const { hook } = memoryLocation({ path })
  const user = userEvent.setup()
  render(<QueryClientProvider client={new QueryClient()}><Router hook={hook}><App /></Router></QueryClientProvider>)
  await user.click(await screen.findByText('Payment history'))
  const history = screen.getByText('Bob paid Alice').closest('details')!
  expect(history.open).toBe(true)
  expect(within(history).getByText('$4.07')).toBeTruthy()
  expect(history.querySelector('time')?.dateTime).toBe(payment.createdAt)
  expect(screen.queryByRole('button', { name: /Record payment|Remove payment/ })).toBeNull()
})

it('matches guest balance, payer and share labels to same-name payment participants', async () => {
  const people = ['a', 'b'].map((id, i) => ({
    id, name: 'Alex', displayName: `Alex · #${i + 1}`, balanceCents: 0, owedCents: 500, contributions: [{ billId: bill.id, owedCents: 500 }],
  }))
  const paymentHistory = [{ fromName: 'Alex · #2', toName: 'Alex · #1', amountCents: 500, createdAt: '2026-11-09T14:45:00Z' }]
  const bills = [{ ...bill, payerId: 'a', totalPaidCents: 1000, missingTotal: false, allocatedCents: 1000 }]
  const billPeople = people.map(person => ({ tabPersonId: person.id, billId: bill.id }))
  vi.spyOn(window, 'fetch').mockImplementation(async () => Response.json({ ...tab, people, paymentHistory, bills, billPeople }))
  const { hook } = memoryLocation({ path: '/edit/te_invite' })
  render(<Router hook={hook}><App /></Router>)
  await userEvent.setup().click(await screen.findByText('Payment history'))
  expect(screen.getByText('Alex · #2 paid Alex · #1')).toBeTruthy()
  expect(screen.getByText('Paid by Alex · #1')).toBeTruthy()
  for (const person of people) expect(screen.getAllByText(person.displayName)).toHaveLength(2)
})

it('shows each unfinished bill under the shared total without a calculation dropdown', async () => {
  const dinner = { ...bill, id: 'two', title: 'Dinner', totalPaidCents: 3000, missingTotal: false, allocatedCents: 2500, allocationGapCents: 500, unassignedDishCount: 1 }
  const totals = { ...tab.totals, knownTotalPaidCents: 3000, allocatedCents: 2500, allocationGapCents: 500, complete: false }
  vi.spyOn(window, 'fetch').mockImplementation(async () => Response.json({ ...tab, bills: [bill, dinner], totals }))
  const { hook } = memoryLocation({ path: '/edit/te_invite' })
  render(<Router hook={hook}><App /></Router>)
  const total = within(await screen.findByRole('region', { name: 'Total shared' }))
  expect(total.getByText('$25.00')).toBeTruthy()
  expect(total.getByText('Excludes Lunch — total not entered.')).toBeTruthy()
  expect(total.getByText('$5.00 left to split from Dinner.')).toBeTruthy()
  expect(screen.queryByText('How totals add up')).toBeNull()
})

it('creates bills lazily, edits an existing bill and stays inside the guest link', async () => {
  const paths: string[] = []
  const bills: typeof bill[] = []
  const fetch = vi.spyOn(window, 'fetch').mockImplementation(async (url, init) => {
    const path = String(url)
    paths.push(path)
    if (path === prefix) return Response.json({ ...tab, bills, people: [
      { id: 'sam', name: 'Sam', contributions: [{ billId: 'prior', owedCents: 0 }] },
    ] })
    if (path === prefix + '/sessions') {
      bills.push({ ...bill })
      return Response.json({ id: bill.id })
    }
    if (path === prefix + '/sessions/one') {
      if (init?.method === 'PATCH') {
        bills[0].title = JSON.parse(String(init.body)).title
        return new Response(null, { status: 204 })
      }
      return Response.json({ session: bills[0], people: [{ id: 'copy', name: 'Sam', sortOrder: 0 }], dishes: [{ id: 'tea', name: 'Tea', unitPriceCents: 320 }], portions: [] })
    }
    if (path.endsWith('/dishes')) return Response.json({ id: 'tea' })
    throw new Error('Unexpected path')
  })
  const user = userEvent.setup()
  const location = memoryLocation({ path: '/edit/te_invite', record: true })
  render(<Router hook={location.hook}><App /></Router>)
  await user.click(await screen.findByRole('button', { name: 'Add receipt' }))
  await user.click(await screen.findByRole('button', { name: /Who's in.*1 person from Tab/ }))
  expect(screen.getByText('Sam')).toBeTruthy()
  expect(paths).toEqual([prefix])
  await user.type(screen.getByLabelText('Item name'), 'Tea')
  await user.type(screen.getByLabelText('Price ($)'), '3.20')
  await user.click(screen.getByRole('button', { name: 'Add item' }))
  await screen.findByRole('heading', { name: 'Lunch' })
  expect(location.history.at(-1)).toBe('/edit/te_invite/bill/one')
  expect(await screen.findByRole('button', { name: /Receipt & items/ })).toHaveProperty('ariaExpanded', 'true')
  await user.click(await screen.findByRole('button', { name: /Who's in.*1 person/ }))
  expect(await screen.findByLabelText('Name for Sam')).toHaveProperty('value', 'Sam')
  await user.click(screen.getByRole('button', { name: 'Back to Tab' }))
  await user.click(await screen.findByRole('link', { name: /Lunch/ }))
  const rename = await screen.findByRole('button', { name: 'Rename' })
  await waitFor(() => expect(rename).toHaveProperty('disabled', false))
  await user.click(rename)
  await user.clear(screen.getByLabelText('Bill name'))
  await user.type(screen.getByLabelText('Bill name'), 'Cafe')
  await user.click(screen.getByRole('button', { name: 'Save name' }))
  await screen.findByRole('heading', { name: 'Cafe' })
  expect(paths.filter(path => path === prefix + '/sessions')).toHaveLength(1)
  expect(paths).toContain(prefix + '/sessions/one/dishes')
  expect(paths.every(path => path.startsWith(prefix))).toBe(true)
  for (const [, init] of fetch.mock.calls) expect(init?.credentials).toBe('omit')
})

it('saves and removes an item using only the guest link', async () => {
  let dishes = [{ id: 'tea', name: 'Tea', unitPriceCents: 320 }]
  const writes: string[] = []
  const fetch = vi.spyOn(window, 'fetch').mockImplementation(async (url, init) => {
    if (url === prefix) return Response.json({ ...tab, bills: [bill] })
    if (url === prefix + '/sessions/one') return Response.json({ session: bill, people: [], dishes, portions: [] })
    if (url !== prefix + '/dishes/tea') throw new Error('Unexpected path')
    if (init?.method === 'PATCH') dishes[0].name = JSON.parse(String(init.body)).name
    else if (init?.method === 'DELETE') dishes = []
    else throw new Error('Unexpected method')
    writes.push(init.method)
    return new Response(null, { status: 200, headers: { 'content-length': '0' } })
  })
  const user = userEvent.setup()
  const { hook } = memoryLocation({ path: '/edit/te_invite/bill/one' })
  render(<Router hook={hook}><App /></Router>)
  const section = await screen.findByRole('button', { name: /Receipt & items/ })
  await screen.findByRole('heading', { name: 'Lunch' })
  if (section.getAttribute('aria-expanded') === 'false') await user.click(section)
  await user.type(screen.getByLabelText('Name for Tea'), ' pot')
  await user.click(screen.getByRole('button', { name: 'Remove Tea' }))
  await waitFor(() => expect(writes).toEqual(['PATCH', 'DELETE']))
  await waitFor(() => expect(screen.queryByLabelText(/Name for Tea/)).toBeNull())
  expect(screen.queryByText(/Recently removed|Recent edits|Undo/)).toBeNull()
  for (const [, init] of fetch.mock.calls) expect(init?.credentials).toBe('omit')
})

it('uses the edit link for uploads and scans without sending the browser session', async () => {
  const fetch = vi.spyOn(window, 'fetch').mockImplementation(async () => Response.json({ items: [], billRevision: '3' }))
  const editor = guestApi('te_invite')
  const revision = await editor.uploadReceipt('one', new File(['photo'], 'a.jpg'))
  await editor.extract('one', revision)
  expect(fetch.mock.calls[1][1]?.headers).toHaveProperty('If-Match', '"3"')
  expect(fetch.mock.calls.map(([path]) => path)).toEqual([editor.receiptUrl('one'), prefix + '/sessions/one/extract'])
  for (const [, init] of fetch.mock.calls) {
    expect(init?.credentials).toBe('omit')
    expect(init?.headers).toHaveProperty('X-Requested-With')
  }
})

it('does not offer editing when a guest link is revoked', async () => {
  vi.spyOn(window, 'fetch').mockResolvedValue(new Response(null, { status: 404 }))
  const { hook } = memoryLocation({ path: '/edit/te_invite/new' })
  render(<Router hook={hook}><App /></Router>)
  expect(await screen.findByText('This edit link is no longer available')).toBeTruthy()
  expect(screen.queryByText('Add item')).toBeNull()
})

it('keeps the two Tab identities distinct when removing people or assigning shares', async () => {
  const people = ['a', 'b'].map(id => ({ id, name: 'Sam', contributions: [{ billId: bill.id }] }))
  const billPeople = people.map(p => ({ id: 'copy-' + p.id, name: p.name, tabPersonId: p.id, billId: bill.id }))
  vi.spyOn(window, 'fetch').mockImplementation(async url => String(url) === prefix
    ? Response.json({ ...tab, bills: [bill], people, billPeople })
    : Response.json({ session: bill, people: billPeople.map((p, sortOrder) => ({ ...p, sortOrder })),
      dishes: [{ id: 'tea', name: 'Tea', unitPriceCents: 320 }], portions: [] }))
  const { hook } = memoryLocation({ path: '/edit/te_invite/bill/one' })
  render(<Router hook={hook}><App /></Router>)
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: /Who's in.*2 people/ }))
  expect(screen.getByLabelText('Name for Sam · Lunch · #1')).toHaveProperty('value', 'Sam')
  expect(screen.getByRole('button', { name: 'Remove Sam · Lunch · #2' })).toBeTruthy()
  await user.click(screen.getByRole('button', { name: /Divvy up/ }))
  await user.click(screen.getByRole('button', { name: /^Tea/ }))
  expect(screen.getByRole('button', { name: "Increase Sam · Lunch · #2's shares of Tea" })).toBeTruthy()
})
