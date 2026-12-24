import { useEffect, useRef, useState } from 'react'
import { CheckCircle2, ImagePlus, Upload } from 'lucide-react'
import { Button } from '../components/ui/Button'

export default function ReceiptUpload() {
  const [link, setLink] = useState(() => ({ token: window.location.hash.slice(1), id: 0 }))
  useEffect(() => {
    function consumeLink() {
      const token = window.location.hash.slice(1)
      window.history.replaceState(window.history.state, '', '/receipt-upload')
      setLink(previous => ({ token, id: previous.id + 1 }))
    }
    window.history.replaceState(window.history.state, '', '/receipt-upload')
    window.addEventListener('hashchange', consumeLink)
    return () => window.removeEventListener('hashchange', consumeLink)
  }, [])
  return <Picker key={link.id} token={link.token} />
}

function Picker({ token: initialToken }: { token: string }) {
  const ticket = useRef(initialToken)
  const [file, setFile] = useState<File>()
  const [preview, setPreview] = useState('')
  const [previewFailed, setPreviewFailed] = useState(false)
  const [state, setState] = useState<'choose' | 'busy' | 'done' | 'failed'>(() =>
    /^up_[A-Za-z0-9_-]{43}$/.test(ticket.current) ? 'choose' : 'failed')
  const [error, setError] = useState('')

  useEffect(() => {
    if (!file) return
    const url = URL.createObjectURL(file)
    setPreview(url)
    return () => URL.revokeObjectURL(url)
  }, [file])

  function choose(photo?: File) {
    if (!photo) return
    setPreviewFailed(false)
    setError('')
    setFile(undefined)
    if (!photo.size || photo.size > 10 * 1024 * 1024) {
      setError('Choose a photo up to 10 MiB.')
    } else if (!/^image\/(jpeg|png|webp|heic|heif|avif)$/i.test(photo.type) && !(photo.type === '' && /\.(jpe?g|png|webp|heic|heif|avif)$/i.test(photo.name))) {
      setError('Choose a JPEG, PNG, WebP, HEIC, HEIF or AVIF photo. PDFs aren’t supported.')
    } else {
      setFile(photo)
    }
  }

  async function stage() {
    if (!file || !ticket.current) return
    const token = ticket.current
    ticket.current = ''
    setState('busy')
    try {
      const response = await fetch('/api/agent/v1/upload_receipt_file', {
        method: 'POST', credentials: 'omit', redirect: 'error',
        headers: { 'Content-Type': 'application/octet-stream', Authorization: `Bearer ${token}` },
        body: file,
      })
      const result = await response.json()
      if (response.ok && result.state === 'ready') setState('done')
      else {
        setError(response.status === 415
          ? 'The file could not be read as a photo.'
          : response.status === 410
            ? 'This link expired or was already used. Ask your agent to check the upload status first.'
            : 'The upload could not be confirmed. Ask your agent to check its status first.')
        setState('failed')
      }
    } catch {
      setError('The upload could not be verified. Ask your agent to check its status first.')
      setState('failed')
    } finally {
      setFile(undefined)
      setPreview('')
    }
  }

  return <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center gap-5 p-5">
    <span className="text-lg font-semibold text-primary">Share</span>
    <section className="space-y-4 rounded-2xl border border-border bg-surface p-5">
      {state === 'done' ? <div role="status" className="space-y-3">
        <CheckCircle2 className="text-primary" size={32} />
        <h1 className="text-xl font-semibold">Photo staged</h1>
        <p>Return to chat and say “done” so your agent can add it to the bill.</p>
      </div> : state === 'failed' ? <div role="alert" className="space-y-3">
        <h1 className="text-xl font-semibold">Check the upload link</h1>
        <p>{error || 'This page needs a one-time link from your agent.'}</p>
        <p className="text-sm text-foreground-muted">Return to chat for a fresh link if needed.</p>
      </div> : <>
        <h1 className="text-xl font-semibold">Upload a receipt photo</h1>
        <p className="text-sm text-foreground-muted">This step sends a photo to Share. Your agent can then add it to a bill. The link works once for 10 minutes.</p>
        {file && <div className="space-y-2">
          {preview && !previewFailed && <img className="max-h-[40dvh] w-full rounded-lg object-contain" src={preview} alt="Selected receipt" onError={() => setPreviewFailed(true)} />}
          {previewFailed && <p className="text-sm">Preview unavailable on this device.</p>}
          <p className="break-all text-xs text-foreground-muted">{file.name}</p>
        </div>}
        <label className="relative flex min-h-12 cursor-pointer items-center justify-center gap-2 rounded-lg border border-border text-sm font-medium focus-within:ring-2 focus-within:ring-primary">
          <ImagePlus size={17} aria-hidden="true" />{file ? 'Choose another photo' : 'Choose photo'}
          <input className="absolute inset-0 w-full cursor-pointer opacity-0" type="file" disabled={state === 'busy'}
            accept="image/jpeg,image/png,image/webp,image/avif,image/heif,image/heic,.heic,.heif"
            onChange={e => { choose(e.target.files?.[0]); e.target.value = '' }} />
        </label>
        {error && <p role="alert" className="text-sm text-danger">{error}</p>}
        <Button className="w-full" disabled={!file || state === 'busy'} onClick={() => void stage()}>
          <Upload size={17} aria-hidden="true" />{state === 'busy' ? 'Uploading…' : 'Stage photo'}
        </Button>
        <p className="text-xs text-foreground-muted">One photo up to 10 MiB. Unused photos expire after 30 minutes.</p>
      </>}
    </section>
  </main>
}
