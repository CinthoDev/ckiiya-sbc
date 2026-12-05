import { useState } from 'react'
import { ArrowDown, ArrowRight, ArrowUp, Pencil, Plus, Trash2, Waypoints, X } from 'lucide-react'
import { api, type ApplyResult, type Endpoint, type Route } from '../lib/api'
import { Button, Card, Empty, ErrorNote, Field, Input, Modal, NumberInput, PageHeader, Pill, Select, Toggle, useConfirm, usePoll, useToast } from '../components/ui'
import { useUser } from '../App'

const blank: Route = { id: 0, name: '', priority: 0, prefix: '', sources: [], destinations: [], strategy: 'failover', enabled: true, description: '' }

function RouteForm({ initial, eps, onClose, onSaved }: { initial: Route; eps: Endpoint[]; onClose: () => void; onSaved: () => void }) {
  const [r, setR] = useState<Route>(initial)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const toast = useToast()
  const set = <K extends keyof Route>(k: K, v: Route[K]) => setR((x) => ({ ...x, [k]: v }))
  const unusedDest = eps.filter((e) => !r.destinations.some((d) => d.endpoint === e.id))

  const move = (i: number, dir: -1 | 1) => {
    const d = [...r.destinations]
    const j = i + dir
    if (j < 0 || j >= d.length) return
    ;[d[i], d[j]] = [d[j], d[i]]
    set('destinations', d)
  }

  const save = async () => {
    setBusy(true)
    setErr('')
    try {
      const res = r.id ? await api.put<{ apply: ApplyResult }>(`/api/routes/${r.id}`, r) : await api.post<{ apply: ApplyResult }>('/api/routes', r)
      toast.applied(`Route ${r.name} saved`, res.apply)
      onSaved()
      onClose()
    } catch (x) {
      setErr((x as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal open onClose={onClose} wide title={r.id ? `Edit route ${initial.name}` : 'Add a route'}
      footer={<><Button onClick={onClose}>Cancel</Button><Button variant="primary" busy={busy} onClick={save}>Save</Button></>}>
      <ErrorNote>{err}</ErrorNote>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label="Name" className="sm:col-span-2"><Input value={r.name} onChange={(e) => set('name', e.target.value)} placeholder="Outbound to MTN" autoFocus /></Field>
        <Field label="Priority" hint="Higher wins when prefixes tie"><NumberInput value={r.priority} onChange={(v) => set('priority', v)} /></Field>
        <Field label="Number starts with" hint="Longest match wins. Empty matches every number." className="sm:col-span-3"><Input value={r.prefix} onChange={(e) => set('prefix', e.target.value)} placeholder="e.g. 256 or 0 or empty" /></Field>
      </div>

      <h4 className="mt-6 mb-2 text-xs font-semibold tracking-wide text-ink-2 uppercase">When the call comes from</h4>
      <div className="flex flex-wrap gap-2">
        <button onClick={() => set('sources', [])} className={`rounded-lg px-3 py-1.5 text-sm ring-1 ring-[var(--ring)] ${r.sources.length === 0 ? 'bg-primary text-primary-ink' : 'bg-surface'}`}>Any trunk or PBX</button>
        {eps.map((e) => {
          const on = r.sources.includes(e.id)
          return (
            <button key={e.id} onClick={() => set('sources', on ? r.sources.filter((x) => x !== e.id) : [...r.sources, e.id])}
              className={`rounded-lg px-3 py-1.5 text-sm ring-1 ring-[var(--ring)] ${on ? 'bg-primary text-primary-ink' : 'bg-surface'}`}>{e.name}</button>
          )
        })}
      </div>

      <h4 className="mt-6 mb-2 text-xs font-semibold tracking-wide text-ink-2 uppercase">Send it to</h4>
      <div className="mb-3 w-64"><Select value={r.strategy} onChange={(v) => set('strategy', v as Route['strategy'])} options={[{ value: 'failover', label: 'In order, fail over to the next' }, { value: 'balance', label: 'Spread by weight' }]} /></div>
      <ul className="space-y-2">
        {r.destinations.map((d, i) => (
          <li key={d.endpoint} className="flex items-center gap-2 rounded-lg bg-surface-2 px-3 py-2">
            <span className="tabular w-5 text-xs text-ink-2">{i + 1}.</span>
            <span className="flex-1 text-sm">{eps.find((e) => e.id === d.endpoint)?.name ?? `#${d.endpoint}`}</span>
            {r.strategy === 'balance' && (
              <label className="flex items-center gap-1.5 text-xs text-ink-2">weight
                <NumberInput className="h-8 w-20" value={d.weight || 1} onChange={(v) => set('destinations', r.destinations.map((x, j) => (j === i ? { ...x, weight: v } : x)))} />
              </label>
            )}
            <button onClick={() => move(i, -1)} className="rounded p-1 text-ink-2 hover:bg-surface" aria-label="Move up"><ArrowUp className="size-4" /></button>
            <button onClick={() => move(i, 1)} className="rounded p-1 text-ink-2 hover:bg-surface" aria-label="Move down"><ArrowDown className="size-4" /></button>
            <button onClick={() => set('destinations', r.destinations.filter((_, j) => j !== i))} className="rounded p-1 text-ink-2 hover:bg-surface" aria-label="Remove"><X className="size-4" /></button>
          </li>
        ))}
      </ul>
      {unusedDest.length > 0 && (
        <div className="mt-2 w-64">
          <Select value="" onChange={(v) => v && set('destinations', [...r.destinations, { endpoint: Number(v), weight: 1 }])}
            options={[{ value: '', label: '+ Add destination…' }, ...unusedDest.map((e) => ({ value: String(e.id), label: e.name }))]} />
        </div>
      )}
      <div className="mt-6"><Toggle checked={r.enabled} onChange={(v) => set('enabled', v)} label="Enabled" /></div>
    </Modal>
  )
}

export function RoutesPage() {
  const user = useUser()
  const isAdmin = user.role === 'admin'
  const { data: routes, reload } = usePoll(() => api.get<Route[]>('/api/routes'), 0)
  const { data: eps } = usePoll(() => api.get<Endpoint[]>('/api/endpoints'), 0)
  const [edit, setEdit] = useState<Route | null>(null)
  const { confirm, dialog } = useConfirm()
  const toast = useToast()
  const name = (id: number) => eps?.find((e) => e.id === id)?.name ?? `#${id}`

  const remove = async (r: Route) => {
    if (!(await confirm(`Delete route ${r.name}?`))) return
    try {
      const res = await api.del<{ apply: ApplyResult }>(`/api/routes/${r.id}`)
      toast.applied(`Route ${r.name} deleted`, res.apply)
      reload()
    } catch (x) { toast.err((x as Error).message) }
  }

  return (
    <>
      <PageHeader title="Routing" subtitle="Where calls go, based on where they come from and the dialled number."
        actions={isAdmin && <Button variant="primary" icon={<Plus className="size-4" />} disabled={!eps?.length} onClick={() => setEdit(blank)}>Add route</Button>} />
      <Card>
        {routes && !routes.length ? (
          <Empty icon={<Waypoints className="size-5" />} title="No routes yet">
            A typical setup has two: calls from your PBX with any number go to the carrier, and calls from the carrier for your number range go to the PBX.
          </Empty>
        ) : (
          <ul className="-my-2 divide-y divide-line">
            {(routes ?? []).map((r) => (
              <li key={r.id} className="flex flex-wrap items-center gap-3 py-3">
                <div className="min-w-48 flex-1">
                  <div className="flex items-center gap-2 font-medium">{r.name}{!r.enabled && <Pill>Disabled</Pill>}</div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-sm text-ink-2">
                    <span>{r.sources.length ? r.sources.map(name).join(', ') : 'Any source'}</span>
                    <span>·</span>
                    <span>number {r.prefix ? <span className="font-mono text-ink">{r.prefix}…</span> : 'any'}</span>
                    <ArrowRight className="size-3.5" />
                    <span className="text-ink">{r.destinations.map((d) => name(d.endpoint) + (r.strategy === 'balance' ? ` (${d.weight || 1})` : '')).join(r.strategy === 'balance' ? ' + ' : ' → ')}</span>
                  </div>
                </div>
                <Pill>{r.strategy === 'balance' ? 'Load balance' : 'Failover'}</Pill>
                {r.priority !== 0 && <Pill>priority {r.priority}</Pill>}
                {isAdmin && <div>
                  <Button variant="ghost" className="h-8 px-2" onClick={() => setEdit(r)} aria-label={`Edit ${r.name}`}><Pencil className="size-4" /></Button>
                  <Button variant="ghost" className="h-8 px-2" onClick={() => remove(r)} aria-label={`Delete ${r.name}`}><Trash2 className="size-4" /></Button>
                </div>}
              </li>
            ))}
          </ul>
        )}
      </Card>
      {edit && eps && <RouteForm initial={edit} eps={eps} onClose={() => setEdit(null)} onSaved={reload} />}
      {dialog}
    </>
  )
}
