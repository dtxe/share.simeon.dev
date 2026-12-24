import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'
import * as presentation from '../src/screens/tabs/tabPresentation.ts'
import { formatCents } from '../src/lib/split.ts'

type Node = { type: any; props: Record<string, any> }
const jsx = (type: any, props: any): Node => ({ type, props: props ?? {} })
function nodes(value: any): Node[] { return Array.isArray(value) ? value.flatMap(nodes) : value?.props ? [value, ...nodes(value.props.children)] : [] }
function text(value: any): string { return Array.isArray(value) ? value.map(text).join(' ') : value?.props ? text(value.props.children) : typeof value === 'string' ? value : '' }
function load(path: string, overrides: Record<string, any> = {}) {
  const exports: Record<string, (props: any) => Node | null> = {}
  const output = ts.transpileModule(readFileSync(new URL(path, import.meta.url), 'utf8'), { compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX } }).outputText
  vm.runInNewContext(output, { exports, require: (name: string) => {
    if (name in overrides) return overrides[name]
    if (name === 'react/jsx-runtime') return { jsx, jsxs: jsx }
    if (name === 'react') return { useState: () => [null, () => {}] }
    if (name === './tabPresentation') return presentation
    if (name === './tabStyles') return { card: '', errorText: String }
    if (name.endsWith('/split')) return { formatCents }
    return new Proxy({}, { get: (_target, key) => key })
  } })
  return exports
}
const bill = { id: 'b1', key: 'b1', title: 'Coffee', billDate: null, totalPaidCents: null, missingTotal: true, subtotalCents: 1500, allocatedCents: 0, allocationGapCents: 0, unassignedDishCount: 0 }
const totals = { allocatedCents: 0, knownTotalPaidCents: 0, missingTotalCount: 1, pendingPeopleCount: 1, complete: false }

test('public partial views have local status pills, not broad may-change or before-paying notices', () => {
  const module = load('../src/screens/tabs/PublicTab.tsx', {
    '@tanstack/react-query': { useQuery: () => ({ data: { title: 'Coffee Tab', notes: null, bills: [bill], totals, people: [{ key: 'p1', name: 'Alex', pending: true, owedCents: 0, contributions: [{ billKey: 'b1', owedCents: 0 }] }] }, dataUpdatedAt: 0 }) },
    '../../lib/api': { api: {}, ApiError: class extends Error {} },
  })
  const tree = module.PublicTab({ token: 'test-token' })
  assert.doesNotMatch(text(tree), /may change|before paying|Check before sharing|Updates when edited/i)
  assert.ok(!nodes(tree).some(node => node.type === 'TabIssues'))
  assert.ok(nodes(tree).some(node => node.type === 'Badge' && text(node) === 'Person not confirmed'))
  assert.equal(nodes(tree).find(node => node.type === 'PersonMoney')!.props.amount, null)
})

test('an entirely unpriced Tab does not present an invented zero total', () => {
  const module = load('../src/screens/tabs/TabCommon.tsx')
  const unknown = module.TabTotalsCard({ totals, bills: [bill] })
  assert.match(text(unknown), /Total shared/)
  assert.match(text(unknown), /So far/)
  assert.match(text(unknown), /Totals not entered/)
  assert.doesNotMatch(text(unknown), /\$0\.00/)
  const free = module.TabTotalsCard({ totals: { ...totals, complete: true }, bills: [{ ...bill, missingTotal: false, totalPaidCents: 0 }] })
  assert.match(text(free), /\$0\.00/)
  assert.ok(!nodes(free).some(node => node.type === 'Badge'))
})

test('read-only Tab links open Bills with a photo only for bills that have one', () => {
  const bills = [{ ...bill, missingTotal: false, totalPaidCents: 1500, receiptKey: 'photo' }, { ...bill, key: 'b2', missingTotal: false, totalPaidCents: 0 }]
  const module = load('../src/screens/tabs/PublicTab.tsx', {
    '@tanstack/react-query': { useQuery: () => ({ data: { title: 'Weekend', bills, totals, people: [] }, dataUpdatedAt: 0 }) },
    '../../lib/api': { api: { publicTabReceiptUrl: (token: string, key: string) => `/api/tab-view/${token}/receipts/${key}` }, ApiError: class extends Error {} },
  })
  const tree = nodes(module.PublicTab({ token: 'view' }))
  assert.equal(tree.find(node => node.type === 'Section')!.props.open, true)
  assert.deepEqual(tree.filter(node => node.type === 'BillStatus').map(node => node.props.receiptUrl), ['/api/tab-view/view/receipts/photo', undefined])
})
