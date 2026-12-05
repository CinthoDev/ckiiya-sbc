import { useState } from 'react'
import { Building2, Pencil, Plus, Server, Trash2, Globe2 } from 'lucide-react'
import { api, type ApplyResult, type Endpoint } from '../lib/api'
import { Button, Card, Empty, ErrorNote, Field, Input, Modal, NumberInput, PageHeader, Pill, Select, StatusBadge, Toggle, useConfirm, usePoll, useToast } from '../components/ui'
import { useUser } from '../App'

const blank = (kind: 'carrier' | 'pbx'): Endpoint => ({
  id: 0, name: '', kind, host: '', port: 5060, transport: 'udp', network: kind === 'pbx' ? 'priv' : 'pub', media: 'rtp',
  allowed_ips: [], max_calls: 0, cps: 0, strip: 0, prefix: '', auth_user: '', auth_pass: '', register: false,
  register_expiry: 600, probe: kind === 'carrier', enabled: true, description: '',
})

function EndpointForm({ initial, onClose, onSaved }: { initial: Endpoint; onClose: () => void; onSaved: () => void }) {
  const [e, setE] = useState<Endpoint>({ ...initial, auth_pass: '' })
  const [ips, setIps] = useState(initial.allowed_ips.join(', '))
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const toast = useToast()
  const set = <K extends keyof Endpoint>(k: K, v: Endpoint[K]) => setE((x) => ({ ...x, [k]: v }))
  const isPbx = e.kind === 'pbx'

  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const body = { ...e, allowed_ips: ips.split(/[\s,]+/).filter(Boolean) }
      const res = e.id
        ? await api.put<{ apply: ApplyResult }>(`/api/endpoints/${e.id}`, body)
        : await api.post<{ apply: ApplyResult }>('/api/endpoints', body)
      toast.applied(`${e.name} saved`, res.apply)
      onSaved()
      onClose()
    } catch (x) {
      setErr((x as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal open onClose={onClose} wide title={e.id ? `Edit ${initial.name}` : isPbx ? 'Add a PBX' : 'Add a carrier trunk'}
      footer={<><Button onClick={onClose}>Cancel</Button><Button variant="primary" busy={busy} onClick={save}>Save</Button></>}>
      <ErrorNote>{err}</ErrorNote>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Name"><Input value={e.name} onChange={(x) => set('name', x.target.value)} placeholder={isPbx ? 'Asterisk' : 'MTN SIP trunk'} autoFocus /></Field>
        <Field label="Type">
          <Select value={e.kind} onChange={(v) => setE((x) => ({ ...x, kind: v as Endpoint['kind'], network: v === 'pbx' ? 'priv' : 'pub' }))}
            options={[{ value: 'carrier', label: 'Carrier / SIP trunk' }, { value: 'pbx', label: 'PBX (Asterisk, FreePBX, 3CX…)' }]} />
        </Field>
        <Field label="Host" hint="IP address or hostname we send calls to.">
          <Input value={e.host} onChange={(x) => set('host', x.target.value)} placeholder={isPbx ? '10.0.0.20' : 'sip.carrier.example'} />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Port"><NumberInput value={e.port} onChange={(v) => set('port', v)} /></Field>
          <Field label="Transport"><Select value={e.transport} onChange={(v) => set('transport', v as Endpoint['transport'])} options={[{ value: 'udp', label: 'UDP' }, { value: 'tcp', label: 'TCP' }, { value: 'tls', label: 'TLS' }]} /></Field>
        </div>
        <Field label="Network side" hint={e.network === 'priv' ? `PBX/LAN side. Your PBX sends calls to the SBC's private port.` : `Internet side. Uses the public IP if one is set.`}>
          <Select value={e.network} onChange={(v) => set('network', v as Endpoint['network'])} options={[{ value: 'pub', label: 'Public (internet)' }, { value: 'priv', label: 'Private (LAN)' }]} />
        </Field>
        <Field label="Media" hint="SRTP encrypts audio to this side; the SBC converts to plain RTP for the other side if needed.">
          <Select value={e.media} onChange={(v) => set('media', v as Endpoint['media'])} options={[{ value: 'rtp', label: 'RTP (plain)' }, { value: 'srtp', label: 'SRTP (encrypted)' }]} />
        </Field>
        <Field label="Accept calls from" hint="Extra IPs or ranges allowed to send calls as this trunk, comma separated. Empty = the host's address." className="sm:col-span-2">
          <Input value={ips} onChange={(x) => setIps(x.target.value)} placeholder="196.43.0.10, 196.43.1.0/24" />
        </Field>
      </div>

      <h4 className="mt-6 mb-3 text-xs font-semibold tracking-wide text-ink-2 uppercase">Limits & number handling</h4>
      <div className="grid gap-4 sm:grid-cols-4">
        <Field label="Max concurrent calls" hint="0 = unlimited"><NumberInput value={e.max_calls} onChange={(v) => set('max_calls', v)} min={0} /></Field>
        <Field label="Max calls per second" hint="0 = unlimited"><NumberInput value={e.cps} onChange={(v) => set('cps', v)} min={0} /></Field>
        <Field label="Strip digits" hint="Removed from the front"><NumberInput value={e.strip} onChange={(v) => set('strip', v)} min={0} /></Field>
        <Field label="Add prefix" hint="Added after stripping"><Input value={e.prefix} onChange={(x) => set('prefix', x.target.value)} placeholder="+256" /></Field>
      </div>

      <h4 className="mt-6 mb-3 text-xs font-semibold tracking-wide text-ink-2 uppercase">Authentication</h4>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Username" hint="Only if the carrier asks for a username and password."><Input value={e.auth_user} onChange={(x) => set('auth_user', x.target.value)} autoComplete="off" /></Field>
        <Field label="Password" hint={initial.has_password ? 'Leave blank to keep the saved password.' : undefined}><Input type="password" value={e.auth_pass ?? ''} onChange={(x) => set('auth_pass', x.target.value)} autoComplete="new-password" /></Field>
        <Toggle checked={e.register} onChange={(v) => set('register', v)} label="Register with this trunk" hint="Send REGISTER so the carrier knows where to deliver calls." />
        {e.register && <Field label="Re-register every (seconds)"><NumberInput value={e.register_expiry} onChange={(v) => set('register_expiry', v)} /></Field>}
      </div>

      <div className="mt-6 grid gap-4 sm:grid-cols-2">
        <Toggle checked={e.probe} onChange={(v) => set('probe', v)} label="Health check (SIP OPTIONS)" hint="Mark the trunk down and fail over when it stops answering." />
        <Toggle checked={e.enabled} onChange={(v) => set('enabled', v)} label="Enabled" />
        <Field label="Notes" className="sm:col-span-2"><Input value={e.description} onChange={(x) => set('description', x.target.value)} /></Field>
      </div>
    </Modal>
  )
}

export function Endpoints() {
  const user = useUser()
  const isAdmin = user.role === 'admin'
  const { data, reload } = usePoll(() => api.get<Endpoint[]>('/api/endpoints'), 10000)
  const [edit, setEdit] = useState<Endpoint | null>(null)
  const { confirm, dialog } = useConfirm()
  const toast = useToast()

  const remove = async (e: Endpoint) => {
    if (!(await confirm(`Delete ${e.name}? Calls to and from it will stop working.`))) return
    try {
      const r = await api.del<{ apply: ApplyResult }>(`/api/endpoints/${e.id}`)
      toast.applied(`${e.name} deleted`, r.apply)
      reload()
    } catch (x) { toast.err((x as Error).message) }
  }

  const groups: { kind: Endpoint['kind']; title: string; icon: React.ReactNode; empty: string }[] = [
    { kind: 'carrier', title: 'Carrier trunks', icon: <Globe2 className="size-4" />, empty: 'Add the SIP trunk your carrier gave you. You will need their IP or hostname, and a username and password if they use one.' },
    { kind: 'pbx', title: 'PBXs', icon: <Building2 className="size-4" />, empty: 'Add your Asterisk or other PBX. Then point its trunk at this SBC\'s private port.' },
  ]

  return (
    <>
      <PageHeader title="Trunks & PBXs" subtitle="Everything the SBC talks to. Calls from addresses not listed here are dropped."
        actions={isAdmin && <>
          <Button icon={<Plus className="size-4" />} onClick={() => setEdit(blank('pbx'))}>Add PBX</Button>
          <Button variant="primary" icon={<Plus className="size-4" />} onClick={() => setEdit(blank('carrier'))}>Add trunk</Button>
        </>} />
      <div className="space-y-4">
        {groups.map((g) => {
          const rows = (data ?? []).filter((e) => e.kind === g.kind)
          return (
            <Card key={g.kind} title={<span className="flex items-center gap-2">{g.icon}{g.title}</span>}>
              {data && !rows.length ? <Empty icon={<Server className="size-5" />} title={`No ${g.title.toLowerCase()} yet`}>{g.empty}</Empty> : (
                <div className="-mx-5 -my-2 overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead><tr className="text-left text-xs text-ink-2">
                      <th className="px-5 py-2 font-medium">Name</th><th className="px-3 py-2 font-medium">Address</th><th className="px-3 py-2 font-medium">Status</th>
                      <th className="px-3 py-2 font-medium">Calls now</th><th className="px-3 py-2 font-medium">Options</th><th className="px-5 py-2" />
                    </tr></thead>
                    <tbody className="divide-y divide-line">
                      {rows.map((e) => (
                        <tr key={e.id} className="hover:bg-surface-2/50">
                          <td className="px-5 py-3"><div className="font-medium">{e.name}</div>{e.description && <div className="text-xs text-ink-2">{e.description}</div>}</td>
                          <td className="px-3 py-3 font-mono text-xs">{e.host}:{e.port} <span className="text-ink-2">{e.transport.toUpperCase()}</span></td>
                          <td className="px-3 py-3"><div className="flex flex-wrap gap-1"><StatusBadge state={e.enabled ? (e.probe ? e.state : 'up') : 'disabled'} />{e.register && <StatusBadge state={e.reg_state?.toLowerCase().includes('registered') && !e.reg_state.toLowerCase().includes('not') ? 'registered' : e.reg_state || 'registering'} />}</div></td>
                          <td className="tabular px-3 py-3">{e.active_calls ?? 0}{e.max_calls ? <span className="text-ink-2"> / {e.max_calls}</span> : ''}</td>
                          <td className="px-3 py-3"><div className="flex flex-wrap gap-1">
                            <Pill>{e.network === 'pub' ? 'Public' : 'Private'}</Pill>
                            {e.media === 'srtp' && <Pill>SRTP</Pill>}
                            {e.cps > 0 && <Pill>{e.cps} cps</Pill>}
                            {(e.strip > 0 || e.prefix) && <Pill>−{e.strip} +{e.prefix || '∅'}</Pill>}
                            {e.auth_user && <Pill>Auth</Pill>}
                          </div></td>
                          <td className="px-5 py-3 text-right whitespace-nowrap">
                            {isAdmin && <>
                              <Button variant="ghost" className="h-8 px-2" onClick={() => setEdit(e)} aria-label={`Edit ${e.name}`}><Pencil className="size-4" /></Button>
                              <Button variant="ghost" className="h-8 px-2" onClick={() => remove(e)} aria-label={`Delete ${e.name}`}><Trash2 className="size-4" /></Button>
                            </>}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Card>
          )
        })}
      </div>
      {edit && <EndpointForm initial={edit} onClose={() => setEdit(null)} onSaved={reload} />}
      {dialog}
    </>
  )
}
