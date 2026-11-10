// Keep empty/invalid input distinct from a genuine zero. Decimal strings are
// converted to cents directly, never rounded into an unintended amount.
export function parseTotalCents(value: string): number | null {
  const text = value.trim()
  if (!/^(?:\d+(?:\.\d{0,2})?|\.\d{1,2})$/.test(text)) return null
  const [whole = '', fraction = ''] = text.split('.')
  const cents = Number(whole || '0') * 100 + Number(fraction.padEnd(2, '0'))
  return Number.isSafeInteger(cents) && cents >= 0 ? cents : null
}
