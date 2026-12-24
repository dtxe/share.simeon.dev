import { afterEach, expect, it, vi } from 'vitest'
import { toUploadableImage } from './image'

const heic = new File(['photo'], 'receipt.heic', { type: 'image/heic' })

function mockNativeImage(decode: () => Promise<void>) {
  const revokeObjectURL = vi.fn()
  vi.stubGlobal('URL', { createObjectURL: () => 'blob:photo', revokeObjectURL })
  vi.stubGlobal('createImageBitmap', vi.fn().mockRejectedValue(new Error('HEIC unsupported')))
  vi.stubGlobal('Image', class {
    naturalWidth = 800
    naturalHeight = 600
    decode = decode
  })
  return revokeObjectURL
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('sends the original HEIC to the server when native decoding fails', async () => {
  const revoke = mockNativeImage(async () => { throw new Error('unsupported') })
  expect(await toUploadableImage(heic)).toBe(heic)
  expect(revoke).toHaveBeenCalledWith('blob:photo')
})

it('still uses native image decoding when bitmap decoding fails', async () => {
  const revoke = mockNativeImage(async () => {})
  const jpeg = new Blob(['jpeg'], { type: 'image/jpeg' })
  const drawImage = vi.fn()
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage } as unknown as CanvasRenderingContext2D)
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(callback => callback(jpeg))
  expect(await toUploadableImage(heic)).toBe(jpeg)
  expect(drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, 800, 600)
  expect(revoke).toHaveBeenCalledWith('blob:photo')
})

it('falls back and revokes the object URL if native decoding never settles', async () => {
  vi.useFakeTimers()
  const revoke = mockNativeImage(() => new Promise(() => {}))
  const result = toUploadableImage(heic)
  await vi.advanceTimersByTimeAsync(10_000)
  expect(await result).toBe(heic)
  expect(revoke).toHaveBeenCalledWith('blob:photo')
})
