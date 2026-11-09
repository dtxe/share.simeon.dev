import { test } from 'node:test'
import assert from 'node:assert/strict'
import { initialGroups, movePerson } from '../src/screens/tabs/tabLogic.ts'
import { guardUnsavedHistory } from '../src/hooks/unsavedHistory.ts'
import type { TabDetail } from '../src/lib/api.ts'

const fixture = {
  people: [{ id: 'canonical', name: 'Sam', owedCents: 0, contributions: [] }],
  billPeople: [
    { id: 'a', billId: '1', name: 'Sam', tabPersonId: 'canonical', owedCents: 1 },
    { id: 'b', billId: '2', name: 'Sam', tabPersonId: null, owedCents: 2 },
    { id: 'c', billId: '3', name: 'Sam', tabPersonId: null, owedCents: 3 },
    { id: 'd', billId: '4', name: 'Other', tabPersonId: null, owedCents: 4 },
  ],
  suggestedPeople: [{ name: 'Sam', personIds: ['b', 'c'] }],
} as TabDetail

test('suggestions stay separate from confirmed mappings and fallback pending people', () => {
  const groups = initialGroups(fixture)
  assert.deepEqual(groups.map(group => [group.origin, group.personIds]), [
    ['confirmed', ['a']], ['suggested', ['b', 'c']], ['pending', ['d']],
  ])
  const merged = movePerson(groups, 'b', 'Sam', 0)
  assert.deepEqual(merged[0].personIds, ['a', 'b'])
  assert.equal(merged[1].origin, 'pending')
  assert.deepEqual(groups[1].personIds, ['b', 'c'])
  assert.equal(movePerson(merged, 'b', 'Sam', 'separate').at(-1)?.origin, 'separate')
})

test('dirty history prompts on back, restores guard on cancel, and continues on confirmation', () => {
  let listener: ((event: PopStateEvent) => void) | undefined
  let pushes = 0
  let backs = 0
  let allowed = false
  const win = {
    location: { href: 'https://example.test/tab/1/people' },
    history: { state: null, pushState: () => { pushes++ }, back: () => { backs++ } },
    addEventListener: (_: string, fn: typeof listener) => { listener = fn },
    removeEventListener: () => { listener = undefined },
  } as unknown as Window
  const dispose = guardUnsavedHistory(win, () => allowed)
  let stopped = 0
  const event = { stopImmediatePropagation: () => { stopped++ } } as PopStateEvent
  listener!(event)
  assert.equal(stopped, 1)
  assert.equal(pushes, 2)
  assert.equal(backs, 0)
  allowed = true
  listener!(event)
  assert.equal(backs, 1)
  assert.equal(stopped, 2)
  listener!(event)
  assert.equal(stopped, 2)
  dispose()
  assert.equal(listener, undefined)
})


test('effect replay reuses an existing guard instead of stacking history entries', () => {
  let state: Record<string, string> | null = null
  let pushes = 0
  const history = {
    get state() { return state },
    pushState: (next: Record<string, string>) => { state = next; pushes++ },
    back: () => {},
  }
  const win = { location: { href: 'https://example.test/' }, history, addEventListener: () => {}, removeEventListener: () => {} } as unknown as Window
  guardUnsavedHistory(win, () => false)()
  guardUnsavedHistory(win, () => false)()
  assert.equal(pushes, 1)
})
