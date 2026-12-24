import assert from 'node:assert/strict'
import test from 'node:test'
import { billFixHref, billIssues, knownPersonAmount, personHasOpenAmounts, plural, sameNameCandidates, totalExclusionCopy } from '../src/screens/tabs/tabPresentation.ts'
import { readTabContext } from '../src/lib/tabContext.ts'
import type { TabBill } from '../src/lib/api.ts'

const bill: TabBill = { id: 'b1', title: 'Dinner', payerId: null, billDate: null, subtotalCents: 14000, totalPaidCents: 15400, allocatedCents: 13200, allocationGapCents: 2200, unassignedDishCount: 1, missingTotal: false }

test('unassigned money explains impact and offers one specific action without duplicating the residual', () => {
  const issues = billIssues(bill)
  assert.equal(issues.length, 1)
  assert.equal(issues[0].badge, '1 item to split')
  assert.match(issues[0].explanation, /\$22\.00.*not included/)
  assert.equal(issues[0].action, 'Assign item')
  assert.match(issues[0].publicExplanation, /sender/)
})

test('the total caveat names every excluded bill and positive residual, not only missing totals', () => {
  const coffee = { ...bill, id: 'coffee', title: 'Coffee stop', totalPaidCents: null, missingTotal: true, allocationGapCents: 0 }
  const dinner = { ...bill, title: 'Friday dinner at Miku' }
  assert.equal(totalExclusionCopy([dinner, coffee]), 'Does not include Coffee stop and $22.00 of Friday dinner at Miku yet.')
  assert.equal(totalExclusionCopy([dinner]), 'Does not include $22.00 of Friday dinner at Miku yet.')
  assert.equal(totalExclusionCopy([{ ...dinner, allocationGapCents: 0 }]), null)
  assert.equal(totalExclusionCopy([{ ...dinner, allocationGapCents: -100 }]), null)
})

test('missing total has an owner action and a distinct recipient explanation, not a zero share', () => {
  const missing = { ...bill, title: 'Coffee', totalPaidCents: null, missingTotal: true, unassignedDishCount: 0, allocationGapCents: 0 }
  const [issue] = billIssues(missing)
  assert.equal(issue.action, 'Enter total')
  assert.match(issue.explanation, /not included yet/)
  assert.match(issue.publicExplanation, /sender has not entered/)
  assert.equal(knownPersonAmount(0, [missing]), null)
  assert.equal(knownPersonAmount(0, [{ ...missing, totalPaidCents: 0, missingTotal: false }]), 0)
})

test('signed and zero-subtotal differences are described honestly, never as invented unassigned dishes', () => {
  const [over] = billIssues({ ...bill, unassignedDishCount: 0, allocationGapCents: -7000 })
  assert.equal(over.badge, 'Shares exceed bill total')
  assert.match(over.explanation, /\$70\.00 above/)
  const [gap] = billIssues({ ...bill, subtotalCents: 0, unassignedDishCount: 0, allocationGapCents: 3000 })
  assert.equal(gap.action, 'Check bill')
  assert.match(gap.explanation, /\$30\.00 is not included/)
})

test('known provisional and separately shown people keep their real amounts', () => {
  const complete = { ...bill, unassignedDishCount: 0, allocationGapCents: 0 }
  const missing = { ...complete, totalPaidCents: null, missingTotal: true }
  assert.equal(knownPersonAmount(8400, [complete, missing]), 8400)
  assert.equal(knownPersonAmount(1200, [complete]), 1200)
  assert.equal(personHasOpenAmounts([complete]), false)
  assert.equal(personHasOpenAmounts([complete, missing]), true)
})

test('all generated issue copy has no parenthetical qualifiers and uses proper singulars', () => {
  for (const sample of [bill, { ...bill, allocationGapCents: -10 }, { ...bill, missingTotal: true, totalPaidCents: null }]) {
    for (const issue of billIssues(sample)) assert.doesNotMatch(Object.values(issue).join(' '), /[()[\]]/)
  }
  assert.equal(plural(1, 'person', 'people'), '1 person')
  assert.equal(plural(2, 'person', 'people'), '2 people')
})

test('same-name suggestions preserve ambiguity and never imply a fuzzy match', () => {
  const people = [{ id: 'a', name: ' É Li ' }, { id: 'b', name: 'é li' }, { id: 'c', name: 'Samantha' }]
  assert.equal(sameNameCandidates('E\u0301  Li', people).length, 2)
  assert.deepEqual(sameNameCandidates('Sam', people), [])
})

test('bill fixes carry internal Tab context and a validated section, not an arbitrary return URL', () => {
  const tabId = '5834ecbe-4d79-4a1d-9a50-2e63af3a55f9'
  const href = billFixHref('bill-id', tabId, 'total')
  assert.deepEqual(readTabContext(href.split('?')[1]), { tabId, focus: 'total' })
  assert.deepEqual(readTabContext('tab=https://evil.example&focus=assign'), { tabId: null, focus: null })
  assert.deepEqual(readTabContext(`tab=${tabId}&focus=unknown`), { tabId, focus: null })
})
