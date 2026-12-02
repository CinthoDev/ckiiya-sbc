import { useState } from 'react'
import { Ban, ShieldCheck, Trash2 } from 'lucide-react'
import { api, type ApplyResult, type Block, type Offender, type SecurityEvent } from '../lib/api'
import { fmtAgo, fmtDateTime, fmtNum } from '../lib/format'
import { Button, Card, Empty, Field, Input, NumberInput, PageHeader, Pill, useConfirm, usePoll, useToast } from '../components/ui'
import { useUser } from '../App'

type Sec = { blocklist: Block[]; events: SecurityEvent[]; top_offenders: Offender[]; rejected: Record<string, number> }

const reasonText: Record<string, string> = {
  untrusted: 'Unknown source',
  scanner: 'SIP scanner',
  flood: 'Flood',
}

export function Security() {
  const user = useUser()
  const isAdmin = user.role === 'admin'
  const { data, reload } = usePoll(() => api.get<Sec>('/api/security'), 10000)
  const [cidr, setCidr] = useState('')
  const [reason, setReason] = useState('')
  const [minutes, setMinutes] = useState(0)
  const [busy, setBusy] = useState(false)
  const toast = useToast()
  const { confirm, dialog } = useConfirm()

  const block = async (ip: string, why: string, mins: number) => {
    setBusy(true)
    try {
      const r = await api.post<{ apply: ApplyResult }>('/api/blocklist', { cidr: ip, reason: why, minutes: mins })
      toast.applied(`${ip} blocked`, r.apply)
      setCidr('')
      setReason('')
      reload()
    } catch (x) { toast.err((x as Error).message) } finally { setBusy(false) }
  }
  const unblock = async (b: Block) => {
    if (!(await confirm(`Unblock ${b.cidr}? It will be able to reach the SBC again.`))) return
    const r = await api.del<{ apply: ApplyResult }>(`/api/blocklist/${b.id}`)
    toast.applied(`${b.cidr} unblocked`, r.apply)
    reload()
  }
  const blocked = new Set(data?.blocklist.map((b) => b.cidr))

  return (
    <>
      <PageHeader title="Security" subtitle="Unknown sources are silently dropped. Repeat offenders are banned automatically (see Settings)." />
      <div className="grid gap-3 lg:grid-cols-4">
        {['untrusted', 'scanner', 'flood', 'blocked'].map((k) => (
          <div key={k} className="rounded-xl bg-surface p-4 ring-1 ring-[var(--ring)]">
            <div className="text-xs font-medium text-ink-2">{k === 'blocked' ? 'Dropped from blocked IPs' : `${reasonText[k] ?? k} requests dropped`}</div>
            <div className="tabular mt-1 text-2xl font-semibold">{fmtNum(data?.rejected?.[k] ?? 0)}</div>
            <div className="text-xs text-ink-2">since the SIP service started</div>
          </div>
        ))}
      </div>

      <div className="mt-3 grid gap-3 lg:grid-cols-2">
        <Card title={`Blocked addresses (${data?.blocklist.length ?? 0})`}>
          {isAdmin && (
            <form className="mb-4 grid grid-cols-[1fr_1fr_auto_auto] items-end gap-2" onSubmit={(e) => { e.preventDefault(); block(cidr, reason, minutes) }}>
              <Field label="IP or range"><Input value={cidr} onChange={(e) => setCidr(e.target.value)} placeholder="45.134.0.0/16" required /></Field>
              <Field label="Reason"><Input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="optional" /></Field>
              <Field label="Minutes"><NumberInput className="w-20" value={minutes} onChange={setMinutes} title="0 = permanent" /></Field>
              <Button variant="primary" busy={busy} icon={<Ban className="size-4" />} type="submit">Block</Button>
            </form>
          )}
          {data && !data.blocklist.length ? <Empty icon={<ShieldCheck className="size-5" />} title="Nothing blocked" /> : (
            <ul className="divide-y divide-line">
              {(data?.blocklist ?? []).map((b) => (
                <li key={b.id} className="flex items-center gap-3 py-2 text-sm">
                  <span className="font-mono text-xs">{b.cidr}</span>
                  <span className="flex-1 truncate text-xs text-ink-2">{b.reason}</span>
                  <Pill>{b.expires_at ? `until ${fmtDateTime(b.expires_at)}` : 'permanent'}</Pill>
                  {isAdmin && <Button variant="ghost" className="h-7 px-2" onClick={() => unblock(b)} aria-label={`Unblock ${b.cidr}`}><Trash2 className="size-4" /></Button>}
                </li>
              ))}
            </ul>
          )}
        </Card>

        <Card title="Top offenders, 24h">
          {data && !data.top_offenders.length ? <Empty icon={<ShieldCheck className="size-5" />} title="All quiet" /> : (
            <ul className="divide-y divide-line">
              {(data?.top_offenders ?? []).map((o) => (
                <li key={o.ip} className="flex items-center gap-3 py-2 text-sm">
                  <span className="w-32 font-mono text-xs">{o.ip}</span>
                  <span className="tabular w-20 text-xs">{o.count} events</span>
                  <span className="flex-1 truncate text-xs text-ink-2">{o.reasons.split(',').map((r) => reasonText[r] ?? r).join(', ')} · {fmtAgo(o.last_ts)}</span>
                  {isAdmin && !blocked.has(o.ip) && <Button className="h-7 px-2 text-xs" onClick={() => block(o.ip, 'manual: ' + o.reasons, 0)}>Block</Button>}
                  {blocked.has(o.ip) && <Pill>Blocked</Pill>}
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>

      <div className="mt-3">
        <Card title="Recent events">
          {data && !data.events.length ? <p className="text-sm text-ink-2">No security events recorded.</p> : (
            <div className="-mx-5 -my-2 max-h-[480px] overflow-auto">
              <table className="w-full text-sm">
                <thead className="sticky top-0 bg-surface"><tr className="text-left text-xs text-ink-2"><th className="px-5 py-2 font-medium">Time</th><th className="px-3 py-2 font-medium">Source</th><th className="px-3 py-2 font-medium">Why</th><th className="px-3 py-2 font-medium">Request</th><th className="px-5 py-2 font-medium">User agent</th></tr></thead>
                <tbody className="divide-y divide-line">
                  {(data?.events ?? []).map((e) => (
                    <tr key={e.id}>
                      <td className="px-5 py-2 whitespace-nowrap text-ink-2">{fmtDateTime(e.ts)}</td>
                      <td className="px-3 py-2 font-mono text-xs">{e.ip}</td>
                      <td className="px-3 py-2 text-xs">{reasonText[e.reason] ?? e.reason}</td>
                      <td className="max-w-72 truncate px-3 py-2 font-mono text-xs">{e.method} {e.ruri}</td>
                      <td className="max-w-48 truncate px-5 py-2 text-xs text-ink-2">{e.ua || '–'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Card>
      </div>
      {dialog}
    </>
  )
}
