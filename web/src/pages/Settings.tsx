import { useEffect, useRef, useState } from 'react'
import { CheckCircle2, Download, Plus, Trash2, Upload, XCircle } from 'lucide-react'
import { api, type ApplyResult, type Settings, type Status, type User } from '../lib/api'
import { fmtDateTime, fmtUptime } from '../lib/format'
import { Button, Card, ErrorNote, Field, Input, Modal, NumberInput, PageHeader, Select, Toggle, useConfirm, usePoll, useToast } from '../components/ui'
import { useUser } from '../App'
import { UpdatesCard } from './UpdatesCard'

function Section({ title, desc, children }: { title: string; desc: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-4 border-b border-line py-6 first:pt-0 last:border-0 last:pb-0 lg:grid-cols-[260px_1fr]">
      <div><h3 className="text-sm font-semibold">{title}</h3><p className="mt-1 text-xs text-ink-2">{desc}</p></div>
      <div className="grid gap-4 sm:grid-cols-2">{children}</div>
    </div>
  )
}

function SystemStatus() {
  const { data: s } = usePoll(() => api.get<Status>('/api/status'), 10000)
  if (!s) return null
  const ok = s.config.state === 'running'
  return (
    <Card title="System status">
      <dl className="grid grid-cols-2 gap-x-6 gap-y-3 text-sm sm:grid-cols-4">
        <div><dt className="text-xs text-ink-2">SIP service</dt><dd className="flex items-center gap-1.5">{s.opensips_up ? <CheckCircle2 className="size-4 text-good" /> : <XCircle className="size-4 text-critical" />}{s.opensips_up ? 'Running' : 'Down'}</dd></div>
        <div><dt className="text-xs text-ink-2">Media relay</dt><dd className="flex items-center gap-1.5">{s.rtpengine_up ? <CheckCircle2 className="size-4 text-good" /> : <XCircle className="size-4 text-critical" />}{s.rtpengine_up ? 'Running' : 'Down'}</dd></div>
        <div><dt className="text-xs text-ink-2">SIP address</dt><dd className="font-mono text-xs">{s.sip_ip}{s.public_ip && ` (public ${s.public_ip})`}</dd></div>
        <div><dt className="text-xs text-ink-2">Host uptime</dt><dd>{fmtUptime(s.uptime_s)}</dd></div>
        <div><dt className="text-xs text-ink-2">Ckiiya SBC</dt><dd>{s.version}</dd></div>
        <div className="col-span-3"><dt className="text-xs text-ink-2">Engine</dt><dd>{s.opensips_version || '–'}</dd></div>
      </dl>
      {!ok && s.config.state !== 'unknown' && (
        <div className="mt-4 rounded-lg bg-critical/10 p-3 text-sm text-critical">
          <div className="font-medium">The SIP service reported: {s.config.state}</div>
          {s.config.message && <pre className="mt-1 font-mono text-xs whitespace-pre-wrap">{s.config.message}</pre>}
        </div>
      )}
      {s.last_apply?.ts > 0 && <p className="mt-4 text-xs text-ink-2">Last change applied {fmtDateTime(s.last_apply.ts)}{s.last_apply.ok ? '' : ` with an error: ${s.last_apply.error}`}.</p>}
    </Card>
  )
}

function Users() {
  const me = useUser()
  const { data, reload } = usePoll(() => api.get<User[]>('/api/users'), 0)
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState({ username: '', password: '', role: 'viewer' })
  const [err, setErr] = useState('')
  const toast = useToast()
  const { confirm, dialog } = useConfirm()
  const add = async () => {
    setErr('')
    try {
      await api.post('/api/users', form)
      toast.ok(`User ${form.username} added`)
      setOpen(false)
      setForm({ username: '', password: '', role: 'viewer' })
      reload()
    } catch (x) { setErr((x as Error).message) }
  }
  return (
    <Card title="Users" action={<Button className="h-8" icon={<Plus className="size-4" />} onClick={() => setOpen(true)}>Add user</Button>}>
      <ul className="divide-y divide-line">
        {(data ?? []).map((u) => (
          <li key={u.id} className="flex items-center justify-between py-2 text-sm">
            <span>{u.username} <span className="text-xs text-ink-2">{u.role === 'admin' ? 'Administrator' : 'Read only'}</span></span>
            {u.id !== me.id && <Button variant="ghost" className="h-7 px-2" aria-label={`Delete ${u.username}`} onClick={async () => {
              if (await confirm(`Delete user ${u.username}?`)) { await api.del(`/api/users/${u.id}`); reload() }
            }}><Trash2 className="size-4" /></Button>}
          </li>
        ))}
      </ul>
      <Modal open={open} onClose={() => setOpen(false)} title="Add user" footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" onClick={add}>Add</Button></>}>
        <ErrorNote>{err}</ErrorNote>
        <div className="grid gap-4">
          <Field label="Username"><Input value={form.username} onChange={(e) => setForm({ ...form, username: e.target.value })} /></Field>
          <Field label="Password" hint="At least 10 characters."><Input type="password" value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} autoComplete="new-password" /></Field>
          <Field label="Role"><Select value={form.role} onChange={(v) => setForm({ ...form, role: v })} options={[{ value: 'viewer', label: 'Read only' }, { value: 'admin', label: 'Administrator' }]} /></Field>
        </div>
      </Modal>
      {dialog}
    </Card>
  )
}

function Password() {
  const [cur, setCur] = useState('')
  const [next, setNext] = useState('')
  const toast = useToast()
  return (
    <Card title="Change your password">
      <form className="grid gap-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end" onSubmit={async (e) => {
        e.preventDefault()
        try { await api.post('/api/password', { current: cur, new: next }); toast.ok('Password changed'); setCur(''); setNext('') } catch (x) { toast.err((x as Error).message) }
      }}>
        <Field label="Current password"><Input type="password" value={cur} onChange={(e) => setCur(e.target.value)} autoComplete="current-password" /></Field>
        <Field label="New password"><Input type="password" value={next} onChange={(e) => setNext(e.target.value)} autoComplete="new-password" /></Field>
        <Button type="submit">Change</Button>
      </form>
    </Card>
  )
}

function Backup() {
  const file = useRef<HTMLInputElement>(null)
  const toast = useToast()
  const { confirm, dialog } = useConfirm()
  const restore = async (f: File) => {
    if (!(await confirm('Restoring replaces all trunks, routes, settings and blocked addresses with the backup. Continue?'))) return
    try {
      const r = await api.post<{ apply: ApplyResult }>('/api/restore', JSON.parse(await f.text()))
      toast.applied('Backup restored', r.apply)
    } catch (x) { toast.err((x as Error).message) }
  }
  return (
    <Card title="Backup & restore">
      <p className="mb-3 text-sm text-ink-2">The backup holds settings, trunks (including their passwords), routes and blocked addresses. Keep it somewhere safe.</p>
      <div className="flex gap-2">
        <a href="/api/backup"><Button icon={<Download className="size-4" />}>Download backup</Button></a>
        <Button icon={<Upload className="size-4" />} onClick={() => file.current?.click()}>Restore…</Button>
        <input ref={file} type="file" accept="application/json" hidden onChange={(e) => e.target.files?.[0] && restore(e.target.files[0])} />
      </div>
      {dialog}
    </Card>
  )
}

export function SettingsPage() {
  const user = useUser()
  const isAdmin = user.role === 'admin'
  const [s, setS] = useState<Settings | null>(null)
  const [detected, setDetected] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const toast = useToast()
  useEffect(() => {
    api.get<{ settings: Settings; detected_ip: string }>('/api/settings').then((r) => { setS(r.settings); setDetected(r.detected_ip) })
  }, [])
  if (!s) return null
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS({ ...s, [k]: v })

  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const r = await api.put<{ settings: Settings; apply: ApplyResult }>('/api/settings', s)
      setS(r.settings)
      toast.applied('Settings saved', r.apply)
    } catch (x) { setErr((x as Error).message) } finally { setBusy(false) }
  }

  return (
    <>
      <PageHeader title="Settings" actions={isAdmin && <Button variant="primary" busy={busy} onClick={save}>Save changes</Button>} />
      <div className="space-y-3">
        <SystemStatus />
        <Card>
          <ErrorNote>{err}</ErrorNote>
          <fieldset disabled={!isAdmin}>
            <Section title="Network" desc="Changing these restarts the SIP service, which drops calls in progress.">
              <Field label="SIP listen address" hint={`Leave empty to use the detected address (${detected}).`}><Input value={s.sip_ip} onChange={(e) => set('sip_ip', e.target.value)} placeholder={detected} /></Field>
              <Field label="Public IP (if behind NAT)" hint="Advertised to carriers in SIP and SDP. Leave empty if the box has a public address."><Input value={s.public_ip} onChange={(e) => set('public_ip', e.target.value)} placeholder="e.g. 41.210.0.10" /></Field>
              <Field label="Public SIP port" hint="Carriers send to this port."><NumberInput value={s.public_port} onChange={(v) => set('public_port', v)} /></Field>
              <Field label="Private SIP port" hint="Point your PBX trunk at this port."><NumberInput value={s.private_port} onChange={(v) => set('private_port', v)} /></Field>
              <Toggle checked={s.tcp} onChange={(v) => set('tcp', v)} label="SIP over TCP" />
              <Toggle checked={s.tls} onChange={(v) => set('tls', v)} label="SIP over TLS" hint="Uses a self-signed certificate until you add your own." />
              {s.tls && <>
                <Field label="TLS port"><NumberInput value={s.tls_port} onChange={(v) => set('tls_port', v)} /></Field>
                <div />
                <Field label="Certificate file"><Input value={s.tls_cert} onChange={(e) => set('tls_cert', e.target.value)} /></Field>
                <Field label="Private key file"><Input value={s.tls_key} onChange={(e) => set('tls_key', e.target.value)} /></Field>
              </>}
              <Field label="RTP ports from"><NumberInput value={s.rtp_min} onChange={(v) => set('rtp_min', v)} /></Field>
              <Field label="RTP ports to" hint="Open this UDP range on your firewall."><NumberInput value={s.rtp_max} onChange={(v) => set('rtp_max', v)} /></Field>
            </Section>
            <Section title="Calls" desc="Timers and what the SBC calls itself.">
              <Field label="Ring timeout (seconds)" hint="Give up on a destination that rings this long, then fail over."><NumberInput value={s.ring_timeout} onChange={(v) => set('ring_timeout', v)} /></Field>
              <Field label="Maximum call length (seconds)" hint="Calls are hung up after this, to clear stuck calls."><NumberInput value={s.max_call_duration} onChange={(v) => set('max_call_duration', v)} /></Field>
              <Field label="Server / User-Agent header" hint="Left empty, the SBC does not name itself in SIP. Set a name only if a carrier asks for one."><Input value={s.user_agent} placeholder="Hidden" onChange={(e) => set('user_agent', e.target.value)} /></Field>
            </Section>
            <Section title="Protection" desc="Flood control applies to unknown sources; trunks have their own limits.">
              <Field label="Flood window (seconds)"><NumberInput value={s.pike_window} onChange={(v) => set('pike_window', v)} /></Field>
              <Field label="Max requests per window" hint="From one unknown IP before it is dropped."><NumberInput value={s.pike_requests} onChange={(v) => set('pike_requests', v)} /></Field>
              <Field label="Scanner user agents (regex)" className="sm:col-span-2"><Input className="font-mono text-xs" value={s.scanner_regex} onChange={(e) => set('scanner_regex', e.target.value)} /></Field>
              <Toggle checked={s.autoban} onChange={(v) => set('autoban', v)} label="Ban repeat offenders automatically" />
              <div />
              {s.autoban && <>
                <Field label="Ban after this many events"><NumberInput value={s.autoban_threshold} onChange={(v) => set('autoban_threshold', v)} /></Field>
                <Field label="…within (seconds)"><NumberInput value={s.autoban_window} onChange={(v) => set('autoban_window', v)} /></Field>
                <Field label="Ban length (seconds)"><NumberInput value={s.autoban_duration} onChange={(v) => set('autoban_duration', v)} /></Field>
              </>}
            </Section>
            <Section title="Data retention" desc="Older data is deleted to keep the disk small.">
              <Field label="Call history (days)"><NumberInput value={s.cdr_days} onChange={(v) => set('cdr_days', v)} /></Field>
              <Field label="SIP traces (hours)"><NumberInput value={s.trace_hours} onChange={(v) => set('trace_hours', v)} /></Field>
              <Field label="Charts (days)"><NumberInput value={s.sample_days} onChange={(v) => set('sample_days', v)} /></Field>
              <Field label="SIP log level"><Select value={String(s.log_level)} onChange={(v) => set('log_level', Number(v))} options={[{ value: '1', label: 'Errors' }, { value: '2', label: 'Warnings' }, { value: '3', label: 'Notices (default)' }, { value: '4', label: 'Debug' }]} /></Field>
            </Section>
          </fieldset>
        </Card>
        {isAdmin && <UpdatesCard settings={s} onSaved={setS} />}
        <div className="grid gap-3 lg:grid-cols-2">
          {isAdmin && <Users />}
          {isAdmin && <Backup />}
          <Password />
        </div>
      </div>
    </>
  )
}
