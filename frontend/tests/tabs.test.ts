import { test } from 'node:test'
import assert from 'node:assert/strict'
import { initialGroups, movePerson, rosterDisposition, sameNameConfirmedGroups } from '../src/screens/tabs/tabLogic.ts'
import { guardUnsavedHistory } from '../src/hooks/unsavedHistory.ts'
import type { TabDetail } from '../src/lib/api.ts'

const fixture: TabDetail = {
  id: 'tab', title: 'Fixture', notes: null, revision: 'r1', createdAt: '2026-11-10', updatedAt: '2026-11-10',
  shareLinkExists: false, shareUrl: null, payments: [], bills: [],
  totals: { subtotalCents: 0, knownTotalPaidCents: 0, allocatedCents: 0, mappedCents: 0, pendingCents: 0, allocationGapCents: 0, missingTotalCount: 0, unassignedDishCount: 0, pendingPeopleCount: 0, complete: false },
  people: [{ id: 'canonical', name: 'Sam', balanceCents: null, owedCents: 0, contributions: [] }],
  billPeople: [
    { id: 'a', billId: '1', name: 'Sam', tabPersonId: 'canonical', owedCents: 1 },
    { id: 'b', billId: '2', name: 'Sam', tabPersonId: null, owedCents: 2 },
    { id: 'c', billId: '3', name: 'Sam', tabPersonId: null, owedCents: 3 },
    { id: 'd', billId: '4', name: 'Other', tabPersonId: null, owedCents: 4 },
  ],
  suggestedPeople: [{ name: 'Sam', personIds: ['b', 'c'] }],
}

test('pending proposals appear first without changing confirmed mappings', () => {
  const groups = initialGroups(fixture)
  assert.deepEqual(groups.map(group => [group.origin, group.personIds]), [
    ['suggested', ['b', 'c']], ['pending', ['d']], ['confirmed', ['a']],
  ])
  assert.deepEqual(sameNameConfirmedGroups(groups, ' sam '), [2])
  assert.deepEqual(sameNameConfirmedGroups(groups, 'Other'), [])
  const merged = movePerson(groups, 'b', 'Sam', 2)
  assert.deepEqual(merged[2].personIds, ['a', 'b'])
  assert.equal(merged[0].origin, 'pending')
  assert.deepEqual(groups[0].personIds, ['b', 'c'])
})

test('separating an appearance inserts the new person beside its source', () => {
  const groups = initialGroups(fixture)
  const separated = movePerson(groups, 'b', 'Sam', 'separate')
  assert.deepEqual(separated.map(group => [group.origin, group.name, group.personIds]), [
    ['pending', 'Sam', ['c']], ['separate', 'Sam', ['b']],
    ['pending', 'Other', ['d']], ['confirmed', 'Sam', ['a']],
  ])
})

test('same-name candidates include existing canonical people without appearances', () => {
  assert.deepEqual(sameNameConfirmedGroups([{ origin: 'confirmed', id: 'x', name: 'Alex', personIds: [] }], 'alex'), [0])
  assert.deepEqual(sameNameConfirmedGroups([{ origin: 'confirmed', id: 'x', name: 'É  Li', personIds: [] }], ' E\u0301 Li '), [0])
})

test('indexed history preserves forward entries and restores multi-step traversals', () => {
  type Entry = { url: string; state: unknown }
  const entries: Entry[] = [{ url: '/home', state: null }]
  let position = 0
  let listener: ((event: PopStateEvent) => void) | undefined
  const notices: string[] = []
  const history = {
    get state() { return entries[position].state },
    pushState(state: unknown, _unused: string, url?: string | URL | null) {
      entries.splice(position + 1)
      entries.push({ state, url: String(url ?? entries[position].url) })
      position++
    },
    replaceState(state: unknown, _unused: string, url?: string | URL | null) {
      entries[position] = { state, url: String(url ?? entries[position].url) }
    },
    go(delta: number) {
      position += delta
      let stopped = false
      listener?.({ state: entries[position].state, stopImmediatePropagation: () => { stopped = true } } as PopStateEvent)
      if (!stopped) notices.push(entries[position].url)
    },
  }
  const win = { history, addEventListener: (_: string, fn: typeof listener) => { listener = fn } } as unknown as Window
  const disposeFirst = guardUnsavedHistory(win, () => true)
  disposeFirst() // StrictMode cleanup
  history.pushState(null, '', '/history')
  history.pushState(null, '', '/tab/A')
  history.pushState(null, '', '/tab/B')
  history.go(-1)
  assert.equal(entries[position].url, '/tab/A')
  let confirm = false
  const dispose = guardUnsavedHistory(win, () => confirm)
  assert.equal(entries.length, 4) // editing does not destroy /tab/B
  history.go(1)
  assert.equal(entries[position].url, '/tab/A')
  assert.deepEqual(notices, ['/tab/A'])
  history.go(-2)
  assert.equal(entries[position].url, '/tab/A')
  assert.deepEqual(notices, ['/tab/A'])
  confirm = true
  history.go(-2)
  assert.equal(entries[position].url, '/home')
  assert.equal(notices.at(-1), '/home')
  dispose()
  history.go(2)
  assert.equal(entries[position].url, '/tab/A')
  history.replaceState({ foo: 1 }, '', '/tab/A?edit=1')
  const clean = guardUnsavedHistory(win, () => false)
  clean() // clean save or cancel does not add an entry
  history.go(-1)
  assert.equal(entries[position].url, '/history')
  assert.equal(entries.length, 4)
})


test('refetched roster refreshes only untouched editors, never dirty or saving drafts', () => {
  assert.equal(rosterDisposition('1', '1', true, false), 'current')
  assert.equal(rosterDisposition('1', '2', false, false), 'refresh')
  assert.equal(rosterDisposition('1', '2', true, false), 'warn')
  assert.equal(rosterDisposition('1', '2', false, true), 'warn')
})
