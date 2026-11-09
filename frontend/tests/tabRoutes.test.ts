import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'

// Node cannot strip TSX. Transpile the real route adapters with the already
// installed compiler and stub their screen dependencies; exercise the transient
// unmatched state that wouter emits during history traversal.
function loadRoutes() {
  let params: Record<string, string> | null = null
  const exports: Record<string, () => unknown> = {}
  const source = readFileSync(new URL('../src/screens/Tab.tsx', import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, jsx: ts.JsxEmit.ReactJSX },
  })
  vm.runInNewContext(outputText, {
    exports,
    require: (name: string) => {
      if (name === 'wouter') return { useRoute: () => [params !== null, params] }
      if (name === 'react/jsx-runtime') return { jsx: (type: string, props: unknown) => ({ type, props }) }
      return { TabSummary: 'summary', TabPeople: 'people', PublicTab: 'public' }
    },
  })
  return { routes: exports, setParams: (value: Record<string, string> | null) => { params = value } }
}

test('Tab route adapters tolerate transient unmatched history destinations', () => {
  const { routes, setParams } = loadRoutes()
  for (const route of Object.values(routes)) {
    setParams(null)
    assert.equal(route(), null)
    setParams({ id: 'tab-a', token: 'public-token' })
    const result = route() as { props: { id?: string; token?: string } }
    assert.ok(result.props.id === 'tab-a' || result.props.token === 'public-token')
    setParams(null)
    assert.equal(route(), null)
  }
})
