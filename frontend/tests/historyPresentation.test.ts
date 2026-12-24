import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import React from 'react'
import * as jsxRuntime from 'react/jsx-runtime'
import { renderToStaticMarkup } from 'react-dom/server'
import ts from 'typescript'
import { formatDate } from '../src/lib/date.ts'

function renderHistory(bills: unknown[], view = '') {
  const exports: Record<string, React.ComponentType> = {}
  const source = readFileSync(new URL('../src/screens/History.tsx', import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX } })
  const pass = ({ children, ...props }: React.PropsWithChildren<Record<string, unknown>>) => React.createElement('button', props, children)
  vm.runInNewContext(outputText, { exports, URLSearchParams, require: (name: string) => {
    if (name === 'react') return React
    if (name === 'react/jsx-runtime') return jsxRuntime
    if (name === 'wouter') return { useLocation: () => ['', () => {}], useSearch: () => view }
    if (name === '@tanstack/react-query') return { useQuery: ({ queryKey }: { queryKey: string[] }) => ({ data: queryKey[0] === 'myBills' ? bills : [] }), useQueryClient: () => ({}), useMutation: () => ({}) }
    if (name.endsWith('useMe')) return { useMe: () => ({}) }
    if (name.endsWith('useActiveOwner')) return { useActiveOwner: () => () => true }
    if (name.endsWith('/api')) return { api: {} }
    if (name.endsWith('/date')) return { formatDate }
    if (name.endsWith('/split')) return { formatCents: (cents: number) => `$${cents / 100}` }
    if (name.endsWith('/Button')) return { Button: pass }
    if (name.endsWith('/Badge')) return { Badge: ({ children }: React.PropsWithChildren) => React.createElement('span', null, children) }
    return { AppHeader: () => null, ProfileDrawer: () => null, Receipt: () => null }
  } })
  return renderToStaticMarkup(React.createElement(exports.default))
}

test('history starts in browse mode and shows creation only for two bills', () => {
  const bill = { id: '1', title: 'Lunch', updatedAt: '2026-01-01', totalPaidCents: null }
  const empty = renderHistory([])
  assert.match(empty, /Start a bill/)
  assert.doesNotMatch(empty, /Combine bills into a Tab|Tab title|checkbox/)
  const one = renderHistory([bill])
  assert.match(one, /No total/)
  assert.doesNotMatch(one, /Combine bills into a Tab|Paid|checkbox/)
  const two = renderHistory([bill, { ...bill, id: '2' }])
  assert.match(two, /Combine bills into a Tab/)
  assert.doesNotMatch(two, /Tab title|checkbox|selected/)
})
