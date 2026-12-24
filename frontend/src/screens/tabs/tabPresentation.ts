import type { TabBill, TabDetail } from '../../lib/api'
import { formatCents } from '../../lib/split.ts'

export type DisplayBill = Omit<TabBill, 'id' | 'payerId'> & { id?: string; key?: string }
export type BillIssue = {
  kind: 'total' | 'items' | 'difference' | 'review' | 'empty'
  badge: string
  explanation: string
  publicExplanation: string
  action: string
  section: 'total' | 'people' | 'assign' | 'receipt'
}

export function plural(count: number, singular: string, pluralForm = `${singular}s`) {
  return `${count} ${count === 1 ? singular : pluralForm}`
}

export function billIssues(bill: DisplayBill): BillIssue[] {
  const issues: BillIssue[] = []
  if (bill.dishCount === 0 || bill.peopleCount === 0) {
    const items = bill.dishCount === 0
    issues.push({
      kind: 'empty', badge: items ? 'No items' : 'No people',
      explanation: items ? 'Add items before splitting this bill.' : 'Add people to split this bill.',
      publicExplanation: items ? 'The sender still needs to add items.' : 'The sender still needs to add people.',
      action: items ? 'Add items' : 'Add people', section: items ? 'receipt' : 'people',
    })
  }
  if (bill.itemsNeedReview || bill.totalNeedsReview || bill.totalSource === 'derived') {
    issues.push({
      kind: 'review', badge: 'Provisional',
      explanation: 'Verify the receipt and total before relying on these shares.',
      publicExplanation: 'These shares are provisional until the receipt is checked.',
      action: 'Review receipt', section: bill.itemsNeedReview ? 'receipt' : 'total',
    })
  }
  if (bill.missingTotal || bill.totalPaidCents === null) {
    issues.push({
      kind: 'total', badge: 'Total not entered',
      explanation: 'Shares for this bill are not included yet. Enter its full total to calculate them.',
      publicExplanation: 'The sender has not entered this bill’s total. Its shares are not included yet.',
      action: 'Enter total', section: 'total',
    })
  }
  if (bill.unassignedDishCount > 0) {
    const amount = !bill.missingTotal && bill.allocationGapCents > 0
      ? `${formatCents(bill.allocationGapCents)} of this bill is not included in people’s shares yet.`
      : 'Choose who shared these items so their cost can be included in the right people’s shares.'
    issues.push({
      kind: 'items', badge: `${plural(bill.unassignedDishCount, 'item')} to split`,
      explanation: amount,
      publicExplanation: !bill.missingTotal && bill.allocationGapCents > 0
        ? `${formatCents(bill.allocationGapCents)} of this bill is not included in people’s shares yet. The sender still needs to choose who shared these items.`
        : 'The sender still needs to choose who shared these items before the bill’s shares can be finished.',
      action: bill.unassignedDishCount === 1 ? 'Assign item' : 'Assign items', section: 'assign',
    })
  }
  // A residual can also come from signed discounts or a zero subtotal. Do not
  // claim it is an unassigned item, or duplicate the same positive residual.
  if (!bill.missingTotal && bill.allocationGapCents !== 0 && (bill.unassignedDishCount === 0 || bill.allocationGapCents < 0)) {
    const over = bill.allocationGapCents < 0
    issues.push({
      kind: 'difference',
      badge: over ? 'Shares exceed bill total' : 'Amount still to split',
      explanation: over
        ? `People’s shares are ${formatCents(-bill.allocationGapCents)} above this bill’s total. Check its prices, discounts and total before using these amounts.`
        : `${formatCents(bill.allocationGapCents)} is not included in anyone’s share. Check this bill’s item prices and total.`,
      publicExplanation: over
        ? `People’s shares are ${formatCents(-bill.allocationGapCents)} above the bill total. The sender needs to check the bill before these amounts can be used.`
        : `${formatCents(bill.allocationGapCents)} is not included in anyone’s share yet. The sender still needs to finish this bill.`,
      action: 'Check bill', section: 'receipt',
    })
  }
  return issues
}

export function billTotalNote(bill: DisplayBill): string | null {
  const { title, allocationGapCents: gap } = bill
  if (bill.missingTotal || bill.totalPaidCents === null) return `Excludes ${title} — total not entered.`
  const review = bill.itemsNeedReview || bill.totalNeedsReview || bill.totalSource === 'derived' ? ' Check the receipt. This total is provisional.' : ''
  if (gap > 0) return `${formatCents(gap)} left to split from ${title}.${review}`
  if (gap < 0) return `Shares for ${title} exceed the bill total by ${formatCents(-gap)}.${review}`
  return review ? `${title} ·${review}` : null
}

export function knownPersonAmount(amount: number, bills: DisplayBill[]): number | null {
  return bills.length > 0 && bills.every(bill => bill.missingTotal || bill.totalPaidCents === null) ? null : amount
}

export function personHasOpenAmounts(bills: DisplayBill[]): boolean {
  return bills.some(bill => billIssues(bill).length > 0)
}

export function billFixHref(billId: string, tabId: string, section: BillIssue['section']) {
  return `/bill/${encodeURIComponent(billId)}?tab=${encodeURIComponent(tabId)}&focus=${section}`
}

export function sameNameCandidates(name: string, people: { id: string; name: string }[]) {
  const key = (value: string) => value.normalize('NFC').trim().replace(/\s+/gu, ' ').toLowerCase()
  return people.filter(person => key(person.name) === key(name))
}

export function personOptions(tab: Pick<TabDetail, 'people' | 'bills'>) {
  const names = new Set<string>()
  const duplicates = new Set<string>()
  for (const { name } of tab.people) {
    if (names.has(name)) duplicates.add(name)
    names.add(name)
  }
  return tab.people.map(({ id, name, contributions }, index) => {
    const bill = tab.bills.find(item => item.id === contributions[0]?.billId)
    const label = duplicates.has(name) ? [name, bill?.title, '#' + (index + 1)].filter(Boolean).join(' · ') : name
    return { id, name, label, active: contributions.length > 0 }
  })
}

// Keep the editable bill name intact. Only the presentation uses the Tab's
// distinguishing label, and only for people explicitly mapped on this bill.
export function billRoster(tab: Pick<TabDetail, 'people' | 'bills' | 'billPeople'> | null | undefined, billId?: string) {
  const options = tab ? personOptions(tab) : []
  const preview = billId ? [] : options.filter(person => person.active)
  const labels = new Map<string, string>()
  if (tab && billId) {
    const byId = new Map(options.map(p => [p.id, p]))
    for (const person of tab.billPeople) {
      if (person.billId !== billId || !person.tabPersonId) continue
      const match = byId.get(person.tabPersonId)
      if (match) labels.set(person.id, person.name === match.name ? match.label : `${person.name} · ${match.label}`)
    }
  }
  return { preview, labels }
}
