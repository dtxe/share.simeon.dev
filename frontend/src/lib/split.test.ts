import { describe, expect, it } from 'vitest'
import cases from '../../../backend/internal/split/testdata/preview.json'
import { previewOwed } from './split'
import { parseMoney } from './money'

describe('backend parity fixtures', () => {
  for (const tc of cases) {
    it(tc.name, () => {
      expect(previewOwed(tc.dishes, tc.portions, tc.peopleIds, tc.totalPaidCents)).toEqual(tc.want)
      expect(previewOwed(tc.dishes, [...tc.portions].reverse(), tc.peopleIds, tc.totalPaidCents)).toEqual(tc.want)
    })
  }
})

it('parses money without partial input or accidental zero', () => {
  for (const invalid of ['', '6oops', 'NaN', 'Infinity', '1.234', '1,000']) expect(parseMoney(invalid)).toBeNull()
  expect(parseMoney('0')).toBe(0)
  expect(parseMoney('.50')).toBe(50)
  expect(parseMoney('-1.25')).toBe(-125)
})
