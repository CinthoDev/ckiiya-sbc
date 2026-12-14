import { useRef, useState } from 'react'
import { AlertTriangle, CheckCircle2, Loader2, RefreshCw, Upload, XCircle } from 'lucide-react'
import { api, type Settings, type Updates } from '../lib/api'
import { Button, Card, Field, Input, Toggle, usePoll, useToast } from '../components/ui'

const busyStates = ['verifying', 'installing', 'checking', 'rolling_back']

function when(iso?: string) {
  if (!iso || iso.startsWith('0001')) return ''
  return new Date(iso).toLocaleString()
}

function StatusLine({ u }: { u: Updates }) {
  const s = u.status
  if (u.queued || busyStates.includes(s.state)) {
    return <p className="flex items-center gap-2 text-sm"><Loader2 className="size-4 animate-spin text-ink-2" />{u.queued ? 'Update queued, starting…' : s.message || 'Updating…'} Calls may drop briefly while services restart.</p>
  }
  if (s.state === 'idle') return null
  const ok = s.state === 'done'
  const Icon = ok ? CheckCircle2 : s.state === 'rolled_back' ? AlertTriangle : XCircle
  const tone = ok ? 'text-good' : s.state === 'rolled_back' ? 'text-warning' : 'text-critical'
  return (
    <div className="text-sm">
      <p className="flex items-start gap-2"><Icon className={`mt-0.5 size-4 shrink-0 ${tone}`} /><span>{s.message} <span className="text-ink-2">{when(s.finished)}</span></span></p>
      {s.log && s.log.length > 0 && (
        <details className="mt-2"><summary className="cursor-pointer text-xs text-ink-2">Details</summary>
          <pre className="mt-1 max-h-48 overflow-auto rounded-lg bg-surface-2 p-2 font-mono text-xs whitespace-pre-wrap">{s.log.join('\n')}</pre>
        </details>
      )}
    </div>
  )
}

export function UpdatesCard({ settings, onSaved }: { settings: Settings; onSaved: (s: Settings) => void }) {
  const { data: u, reload } = usePoll(() => api.get<Updates>('/api/updates'), 5000)
  const file = useRef<HTMLInputElement>(null)
  const [progress, setProgress] = useState<number | null>(null)
  const [url, setUrl] = useState(settings.update_url)
  const toast = useToast()
  if (!u) return null

  const save = async (patch: Partial<Settings>) => {
    try {
      const r = await api.put<{ settings: Settings }>('/api/settings', { ...settings, ...patch })
      onSaved(r.settings)
      toast.ok('Saved')
    } catch (x) { toast.err((x as Error).message) }
  }

  const upload = (f: File) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', '/api/updates/upload')
    xhr.setRequestHeader('Content-Type', 'application/octet-stream')
    xhr.setRequestHeader('X-Ckiiya-Upload', '1')
    xhr.upload.onprogress = (e) => e.lengthComputable && setProgress(Math.round((e.loaded / e.total) * 100))
    xhr.onloadend = () => {
      setProgress(null)
      if (file.current) file.current.value = ''
      let msg = xhr.statusText
      try { msg = JSON.parse(xhr.responseText).error ?? msg } catch { /* not JSON */ }
      if (xhr.status === 202) toast.ok('Update file accepted (signature OK). Installing…')
      else toast.err(msg || 'Upload failed')
      reload()
    }
    xhr.send(f)
  }

  const check = async () => {
    try { await api.post('/api/updates/check'); reload() } catch (x) { toast.err((x as Error).message) }
  }
  const install = async () => {
    try { await api.post('/api/updates/install'); toast.ok('Downloading the update…'); reload() } catch (x) { toast.err((x as Error).message) }
  }

  if (!u.appliance) {
    return (
      <Card title="Updates">
        <p className="text-sm text-ink-2">This SBC runs in containers. Update it by pulling the new images: <code className="font-mono text-xs">docker compose pull &amp;&amp; docker compose up -d</code>.</p>
      </Card>
    )
  }

  const busy = u.queued || busyStates.includes(u.status.state) || u.online.busy || progress !== null
  const sec = u.security
  return (
    <Card title="Updates">
      <div className="space-y-5">
        <StatusLine u={u} />

        <div>
          <h3 className="text-sm font-semibold">Ckiiya SBC releases</h3>
          <p className="mt-1 text-sm text-ink-2">
            Running {u.version}.{' '}
            {u.online.available && u.online.latest ? <>Version <strong className="text-ink">{u.online.latest.version}</strong> is available.</>
              : u.online.checked ? 'This is the latest release.' : ''}
            {u.online.error && <span className="text-critical"> {u.online.error}</span>}
          </p>
          <div className="mt-3 flex flex-wrap gap-2">
            <Button icon={<RefreshCw className="size-4" />} onClick={check} disabled={busy}>Check now</Button>
            {u.online.available && <Button variant="primary" onClick={install} disabled={busy}>Download and install {u.online.latest?.version}</Button>}
            <Button icon={<Upload className="size-4" />} onClick={() => file.current?.click()} disabled={busy}>
              {progress !== null ? `Uploading ${progress}%` : 'Install from file…'}
            </Button>
            <input ref={file} type="file" accept=".update" hidden onChange={(e) => e.target.files?.[0] && upload(e.target.files[0])} />
          </div>
          <p className="mt-2 text-xs text-ink-2">Offline: download the .update file from the release page, then install it here or from a USB stick with <code className="font-mono">ckiiya-sbc update apply FILE</code>. Only files signed by Ckiiya SBC are accepted, and a failed update rolls back on its own.</p>
        </div>

        <div className="grid gap-4 sm:grid-cols-2">
          <Toggle checked={settings.update_auto_install} onChange={(v) => save({ update_auto_install: v })} label="Install new releases automatically" hint="Checked once a day. Services restart briefly during the update." />
          <Toggle checked={settings.security_updates} onChange={(v) => save({ security_updates: v })} label="Nightly Debian security updates" hint="Needs internet access. Offline appliances get them in each update file." />
          <Field label="Update server" hint="Where releases are published. Change it to use your own mirror." className="sm:col-span-2">
            <div className="flex gap-2"><Input className="font-mono text-xs" value={url} onChange={(e) => setUrl(e.target.value)} />
              {url !== settings.update_url && <Button onClick={() => save({ update_url: url })}>Save</Button>}</div>
          </Field>
        </div>

        {sec && (
          <p className="flex items-start gap-2 text-sm">
            {sec.ok ? <CheckCircle2 className="mt-0.5 size-4 shrink-0 text-good" /> : <XCircle className="mt-0.5 size-4 shrink-0 text-critical" />}
            <span>Security updates last ran {when(sec.last_run)}: {sec.message}{sec.upgraded && sec.upgraded.length > 0 && ` (${sec.upgraded.length} packages)`}</span>
          </p>
        )}
        {(u.status.reboot_required || sec?.reboot_required) && (
          <p className="flex items-start gap-2 text-sm"><AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" />A new Linux kernel is installed. Restart the SBC at a quiet time to start using it.</p>
        )}
      </div>
    </Card>
  )
}
