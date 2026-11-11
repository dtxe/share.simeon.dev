export type BillFocus = 'receipt' | 'people' | 'total' | 'assign'

export function readTabContext(search: string): { tabId: string | null; focus: BillFocus | null } {
  const params = new URLSearchParams(search)
  const id = params.get('tab') ?? ''
  if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(id)) return { tabId: null, focus: null }
  const focus = params.get('focus')
  return { tabId: id, focus: focus === 'receipt' || focus === 'people' || focus === 'total' || focus === 'assign' ? focus : null }
}
