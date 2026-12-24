import type { TabBill } from '../../lib/api'
import { formatCents } from '../../lib/split.ts'

export type DisplayBill = Omit<TabBill, 'id' | 'payerId'> & { id?: string; key?: string }
export type BillIssue = {
  kind: 'total' | 'items' | 'difference'
  badge: string
  explanation: string
  publicExplanation: string
  action: string
  section: 'total' | 'assign' | 'receipt'
}

export function plural(count: number, singular: string, pluralForm = `${singular}s`) {
  return `${count} ${count === 1 ? singular : pluralForm}`
}

export function billIssues(bill: DisplayBill): BillIssue[] {
  const issues: BillIssue[] = []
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

export function totalExclusionCopy(bills: DisplayBill[]): string | null {
  const excluded = [
    ...bills.filter(bill => bill.missingTotal || bill.totalPaidCents === null).map(bill => bill.title),
    ...bills.filter(bill => !bill.missingTotal && bill.totalPaidCents !== null && bill.allocationGapCents > 0)
      .map(bill => `${formatCents(bill.allocationGapCents)} of ${bill.title}`),
  ]
  return excluded.length ? `Does not include ${new Intl.ListFormat('en', { style: 'long', type: 'conjunction' }).format(excluded)} yet.` : null
}

export function knownPersonAmount(amount: number, bills: DisplayBill[]): number | null {
  return bills.length > 0 && bills.every(bill => bill.missingTotal || bill.totalPaidCents === null) ? null : amount
}

export function personHasOpenAmounts(bills: DisplayBill[]): boolean {
  return bills.some(bill => bill.missingTotal || bill.totalPaidCents === null || bill.unassignedDishCount > 0 || bill.allocationGapCents !== 0)
}

export function billFixHref(billId: string, tabId: string, section: BillIssue['section']) {
  return `/bill/${encodeURIComponent(billId)}?tab=${encodeURIComponent(tabId)}&focus=${section}`
}

export function sameNameCandidates(name: string, people: { id: string; name: string }[]) {
  const key = (value: string) => value.normalize('NFC').trim().replace(/\s+/gu, ' ').toLowerCase()
  return people.filter(person => key(person.name) === key(name))
}
