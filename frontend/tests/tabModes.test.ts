import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'
import * as presentation from '../src/screens/tabs/tabPresentation.ts'

type Element = { type: string | ((props: any) => any); props: Record<string, any> }
const fixture = {
  id: 'tab-a', title: 'Weekend', notes: null, revision: 'r1', createdAt: '', updatedAt: '', shareLinkExists: false, shareUrl: null, payments: [],
  bills: [{ id: 'b1', title: 'Dinner', payerId: null, billDate: null, subtotalCents: 1000, totalPaidCents: 1100, allocatedCents: 1100, allocationGapCents: 0, unassignedDishCount: 0, missingTotal: false }],
  people: [], billPeople: [], suggestedPeople: [],
  totals: { subtotalCents: 1000, knownTotalPaidCents: 1100, allocatedCents: 1100, mappedCents: 1100, pendingCents: 0, allocationGapCents: 0, missingTotalCount: 0, unassignedDishCount: 0, pendingPeopleCount: 0, complete: true },
}

function text(value: any): string {
  if (Array.isArray(value)) return value.map(text).join('')
  if (value && typeof value === 'object') return text(value.props?.children)
  return typeof value === 'string' || typeof value === 'number' ? String(value) : ''
}
function elements(root: any): Element[] {
  if (Array.isArray(root)) return root.flatMap(elements)
  if (!root || typeof root !== 'object' || !root.props) return []
  return [root, ...elements(root.props.children)]
}
function harness(empty = false) {
  let stateIndex = 0
  let mutationIndex = 0
  let pending = false
  let shareCalls = 0
  let confirmCalls = 0
  let errorStatus: number | null = null
  let submittedDraft: any = null
  class FakeApiError extends Error { status: number; constructor(status: number) { super('Conflict'); this.status = status } }
  const state: any[] = []
  const tab = structuredClone(fixture)
  if (empty) tab.bills = []
  let liveBills: any[] = tab.bills.map(bill => ({ ...bill, updatedAt: '2026-11-10' }))
  let cachedBills = liveBills
  const jsx = (type: Element['type'], props: Element['props']) => ({ type, props: props ?? {} })
  const exports: Record<string, (props: any) => Element> = {}
  const componentNames = new Proxy({}, { get: (_object, name) => name })
  const api = {
    shareTab: async () => { shareCalls++; return { shareUrl: 'http://example.test/t/token', shareLinkExists: true } },
    getTab: async () => ({ ...tab, title: 'Saved elsewhere', revision: 'r2', bills: tab.bills.filter(bill => liveBills.some(item => item.id === bill.id)) }),
    getMyBills: async () => liveBills,
  }
  const source = readFileSync(new URL('../src/screens/tabs/TabSummary.tsx', import.meta.url), 'utf8')
  const output = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX } }).outputText
  vm.runInNewContext(output, {
    exports, window: { scrollTo() {}, confirm: () => { confirmCalls++; return true } },
    require: (name: string) => {
      if (name === 'react/jsx-runtime') return { jsx, jsxs: jsx, Fragment: 'fragment' }
      if (name === 'react') return {
        useState: (initial: any) => {
          const index = stateIndex++
          if (!(index in state)) state[index] = typeof initial === 'function' ? initial() : initial
          return [state[index], (value: any) => { state[index] = typeof value === 'function' ? value(state[index]) : value }]
        },
        useRef: (initial: any) => { const index = stateIndex++; if (!(index in state)) state[index] = { current: initial }; return state[index] },
      }
      if (name === 'wouter') return { Link: 'Link', useLocation: () => ['', () => {}] }
      if (name === '@tanstack/react-query') return {
        useQuery: (options: any) => ({ data: options.queryKey[0] === 'myBills' ? cachedBills : tab }),
        useQueryClient: () => ({ invalidateQueries: async () => {}, setQueryData(key: string[], data: any) { if (key[0] === 'myBills') cachedBills = data } }),
        useMutation: () => { const first = mutationIndex++ === 0; return { isPending: first && pending, isError: first && errorStatus !== null, error: errorStatus === null ? null : new FakeApiError(errorStatus), reset() { errorStatus = null }, mutate(value: any) { submittedDraft = value } } },
      }
      if (name.endsWith('/useActiveOwner')) return { useActiveOwner: () => () => true }
      if (name.endsWith('/useUnsavedWarning')) return { useUnsavedWarning() {} }
      if (name.endsWith('/api')) return { api, ApiError: FakeApiError }
      if (name === './tabPresentation') return presentation
      if (name === './tabStyles') return { card: '', field: '', errorText: String }
      return componentNames
    },
  })
  const render = () => {
    stateIndex = 0; mutationIndex = 0
    const outer = exports.TabSummary({ id: tab.id })
    return (outer.type as (props: any) => Element)(outer.props)
  }
  const button = (tree: Element, label: string) => elements(tree).find(node => node.type === 'Button' && text(node.props.children) === label)
  return { render, button, setPending: (value: boolean) => { pending = value }, shareCalls: () => shareCalls, confirmCalls: () => confirmCalls, conflict: () => { errorStatus = 409 }, dropSource: () => { liveBills = [] }, submitted: () => submittedDraft }
}

test('metadata editing reveals only draft actions and freezes draft controls while saving', () => {
  const h = harness()
  let tree = h.render()
  h.button(tree, 'Edit Tab')!.props.onClick()
  tree = h.render()
  for (const label of ['Share Tab', 'Review people', 'Edit people', 'Delete Tab']) assert.equal(h.button(tree, label), undefined)
  assert.equal(h.button(tree, 'Save changes')!.props.disabled, true)
  elements(tree).find(node => node.type === 'textarea')!.props.onChange({ target: { value: 'New note' } })
  tree = h.render()
  assert.equal(h.button(tree, 'Save changes')!.props.disabled, false)
  h.setPending(true)
  tree = h.render()
  assert.ok(elements(tree).filter(node => ['input', 'textarea', 'fieldset'].includes(String(node.type)) && node.props.type !== 'checkbox').every(node => node.props.disabled))
  // Member checkboxes inherit disabled from their fieldset in the real DOM.
  assert.equal(elements(tree).find(node => node.type === 'fieldset')!.props.disabled, true)
  assert.equal(h.button(tree, 'Cancel')!.props.disabled, true)
})

test('opening sharing never creates a public link without an explicit create action', () => {
  const h = harness()
  let tree = h.render()
  h.button(tree, 'Share Tab')!.props.onClick()
  tree = h.render()
  const drawer = elements(tree).find(node => node.type === 'ShareLinkDrawer')!
  assert.equal(drawer.props.open, true)
  assert.equal(h.shareCalls(), 0)
  drawer.props.onCreate()
  assert.equal(h.shareCalls(), 1)
})

test('opening then cancelling an untouched editor does not ask to discard changes', () => {
  const h = harness()
  h.button(h.render(), 'Edit Tab')!.props.onClick()
  h.button(h.render(), 'Cancel')!.props.onClick()
  assert.equal(h.confirmCalls(), 0)
  assert.ok(h.button(h.render(), 'Share Tab'))
})

test('an empty saved Tab shows Add bills, not zero totals or irrelevant people/share actions', () => {
  const h = harness(true)
  const tree = h.render()
  assert.ok(h.button(tree, 'Add bills'))
  assert.equal(h.button(tree, 'Share Tab'), undefined)
  assert.equal(h.button(tree, 'Review people'), undefined)
  assert.ok(!elements(tree).some(node => node.type === 'TabTotalsCard'))
})

test('stale saves require review, preserve the draft and prune only unavailable source bills on explicit acceptance', async () => {
  const h = harness()
  h.button(h.render(), 'Edit Tab')!.props.onClick()
  elements(h.render()).find(node => node.type === 'textarea')!.props.onChange({ target: { value: 'Keep my note' } })
  h.conflict()
  h.dropSource()
  let tree = h.render()
  assert.equal(h.button(tree, 'Save changes')!.props.disabled, true)
  h.button(tree, 'Review latest Tab')!.props.onClick()
  await new Promise(resolve => setImmediate(resolve))
  tree = h.render()
  assert.equal(elements(tree).find(node => node.type === 'textarea')!.props.value, 'Keep my note')
  h.button(tree, 'Keep my draft for saving')!.props.onClick()
  tree = h.render()
  assert.equal(h.button(tree, 'Save changes')!.props.disabled, false)
  h.button(tree, 'Save changes')!.props.onClick()
  assert.equal(h.submitted().notes, 'Keep my note')
  assert.equal(h.submitted().revision, 'r2')
  assert.equal(h.submitted().billIds.length, 0)
})

test('sharing defaults to view only and explicitly switches to an independent edit link', () => {
  const h = harness()
  h.button(h.render(), 'Share Tab')!.props.onClick()
  const drawer = () => elements(h.render()).find(node => node.type === 'ShareLinkDrawer')!.props
  assert.equal(drawer().editing, false)
  assert.match(drawer().disclosure, /receipt photos/)
  drawer().accessOptions.props.onChange('edit')
  assert.equal(drawer().editing, true)
  assert.match(drawer().disclosure, /original bills/)
  assert.equal(h.shareCalls(), 0)
  drawer().onOpenChange(false)
  h.button(h.render(), 'Share Tab')!.props.onClick()
  assert.equal(drawer().editing, false)
})
