import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'
import { parseTotalCents } from '../src/lib/parseTotal.ts'

function component(onSave: (cents: number) => Promise<void>) {
  const state: any[] = []
  let index = 0
  let serverPaid: number | null = null
  const exports: Record<string, (props: any) => any> = {}
  const jsx = (type: any, props: any) => ({ type, props })
  const source = readFileSync(new URL('../src/sections/TotalPaidSection.tsx', import.meta.url), 'utf8')
  vm.runInNewContext(ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX } }).outputText, {
    exports,
    Node: class {},
    require: (name: string) => {
      if (name === 'react/jsx-runtime') return { jsx, jsxs: jsx }
      if (name === 'react') return {
        useEffect() {},
        useState: (initial: any) => { const slot = index++; if (!(slot in state)) state[slot] = typeof initial === 'function' ? initial() : initial; return [state[slot], (value: any) => { state[slot] = value }] },
        useRef: (initial: any) => { const slot = index++; if (!(slot in state)) state[slot] = { current: initial }; return state[slot] },
      }
      if (name.endsWith('/parseTotal')) return { parseTotalCents }
      return { formatCents: String, Button: 'Button', Badge: 'Badge' }
    },
  })
  const render = () => { index = 0; return exports.TotalPaidSection({ subtotalCents: 1500, totalPaidCents: serverPaid, fromReceipt: false, onSave: async (cents: number) => { await onSave(cents); serverPaid = cents } }) }
  const nodes = (tree: any): any[] => Array.isArray(tree) ? tree.flatMap(nodes) : tree?.props ? [tree, ...nodes(tree.props.children)] : []
  return { render, nodes, input: (tree: any) => {
    const node = nodes(tree).find(node => node.type === 'input')
    return { ...node, props: { ...node.props, onBlur: () => node.props.onBlur({ relatedTarget: null }) } }
  } }
}
const flush = () => new Promise(resolve => setImmediate(resolve))

test('total input distinguishes invalid/empty from zero and does not silently round', () => {
  for (const value of ['', ' ', 'oops', '1.234', '-1', '1..5', '9e4', 'Infinity', '999999999999999999999']) assert.equal(parseTotalCents(value), null)
  assert.equal(parseTotalCents('0'), 0)
  assert.equal(parseTotalCents('16.50'), 1650)
  assert.equal(parseTotalCents('.50'), 50)
  assert.equal(parseTotalCents('16.'), 1600)
})

test('saving a total freezes the field and failures preserve the draft with a working retry', async () => {
  let reject: (error: Error) => void = () => {}
  let calls = 0
  const h = component(async () => { calls++; if (calls === 1) await new Promise((_resolve, fail) => { reject = fail }) })
  let tree = h.render()
  h.input(tree).props.onChange({ target: { value: '16.50' } })
  h.input(h.render()).props.onBlur()
  tree = h.render()
  assert.equal(h.input(tree).props.disabled, true)
  h.input(tree).props.onBlur()
  assert.equal(calls, 1)
  reject(new Error('network failure'))
  await flush()
  tree = h.render()
  assert.equal(h.input(tree).props.value, '16.50')
  assert.equal(h.input(tree).props.disabled, false)
  assert.ok(h.nodes(tree).some(node => node.props.role === 'alert'))
  h.nodes(tree).find(node => node.type === 'Button' && node.props.children === 'Save total').props.onClick()
  await flush()
  tree = h.render()
  assert.ok(!h.nodes(tree).some(node => node.props.role === 'alert'))
  h.input(tree).props.onBlur()
  assert.equal(calls, 2)
})

test('invalid input never saves an invented zero', () => {
  let calls = 0
  const h = component(async () => { calls++ })
  h.input(h.render()).props.onChange({ target: { value: 'not a number' } })
  const tree = h.render()
  assert.equal(h.input(tree).props['aria-invalid'], true)
  h.input(tree).props.onBlur()
  assert.equal(calls, 0)
})
