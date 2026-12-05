import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ShieldAlert } from 'lucide-react'
import { api, type Dashboard as D, type Endpoint, type Point } from '../lib/api'
import { fmtDuration, fmtNum, fmtUptime, fmtAgo } from '../lib/format'
import { Card, PageHeader, StatusBadge, cx, usePoll } from '../components/ui'
import { BarList, Meter, TimeChart } from '../components/Chart'

const ranges = ['15m', '1h', '6h', '24h', '7d'] as const
const rangeSecs: Record<string, number> = { '15m': 900, '1h': 3600, '6h': 21600, '24h': 86400, '7d': 604800 }

function Stat({ label, value, sub, tone }: { label: string; value: string; sub?: string; tone?: 'bad' }) {
  return (
    <div className="rounded-xl bg-surface p-4 ring-1 ring-[var(--ring)]">
      <div className="text-xs font-medium text-ink-2">{label}</div>
      <div className={cx('tabular mt-1 font-display text-2xl font-semibold tracking-tight', tone === 'bad' && 'text-critical')}>{value}</div>
      {sub && <div className="mt-0.5 text-xs text-ink-2">{sub}</div>}
    </div>
  )
}

export function Dashboard() {
  const [range, setRange] = useState<(typeof ranges)[number]>('1h')
  const { data: d } = usePoll(() => api.get<D>('/api/dashboard'), 5000)
  const { data: eps } = usePoll(() => api.get<Endpoint[]>('/api/endpoints'), 30000)
  const { data: m } = usePoll(
    () => api.get<{ step: number; from: number; series: Record<string, Point[]> }>(`/api/metrics?range=${range}&names=active_calls,cps,media_mbps,rejected_ps`),
    10000,
    [range],
  )
  const now = Math.floor(Date.now() / 1000)
  const from = now - rangeSecs[range]
  const live = d?.live
  const names = new Map((eps ?? []).map((e) => [e.id, e.name]))
  const s24 = d?.last_24h

  return (
    <>
      <PageHeader
        title="Dashboard"
        subtitle={live ? `Live · refreshed every 5 seconds · up ${fmtUptime(live.uptime_s)}` : 'Loading…'}
      />

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Stat label="Active calls" value={fmtNum(live?.active_calls ?? 0)} sub={`${fmtNum(live?.media_sessions ?? 0)} media sessions`} />
        <Stat label="Calls per second" value={fmtNum(live?.cps ?? 0, 2)} sub={`${fmtNum(live?.sip_rps ?? 0, 1)} SIP requests/s`} />
        <Stat label="Answer rate, 24h" value={s24?.total ? `${fmtNum(s24.asr, 1)}%` : '–'} sub={s24 ? `${fmtNum(s24.answered)} of ${fmtNum(s24.total)} calls` : undefined} />
        <Stat label="Avg call length, 24h" value={s24?.answered ? fmtDuration(s24.acd) : '–'} sub={s24 ? `${fmtNum(s24.total_minutes, 0)} minutes total` : undefined} />
      </div>

      <div className="mt-6 mb-3 flex items-center justify-between">
        <h2 className="text-sm font-semibold">Trends</h2>
        <div className="flex rounded-lg bg-surface p-0.5 ring-1 ring-[var(--ring)]" role="tablist" aria-label="Time range">
          {ranges.map((r) => (
            <button key={r} role="tab" aria-selected={r === range} onClick={() => setRange(r)} className={cx('rounded-md px-2.5 py-1 text-xs font-medium', r === range ? 'bg-primary text-primary-ink' : 'text-ink-2 hover:text-ink')}>{r}</button>
          ))}
        </div>
      </div>
      <div className="grid gap-3 lg:grid-cols-2">
        <Card title="Active calls"><TimeChart label="Active calls" points={m?.series.active_calls ?? []} from={from} to={now} digits={0} /></Card>
        <Card title="Calls per second"><TimeChart label="Calls per second" points={m?.series.cps ?? []} from={from} to={now} digits={2} /></Card>
        <Card title="Media bandwidth (Mbit/s)"><TimeChart label="Media bandwidth" points={m?.series.media_mbps ?? []} from={from} to={now} unit=" Mbit/s" digits={2} /></Card>
        <Card title="Blocked or rejected requests per second"><TimeChart label="Rejected requests" points={m?.series.rejected_ps ?? []} from={from} to={now} digits={2} /></Card>
      </div>

      <div className="mt-6 grid gap-3 lg:grid-cols-3">
        <Card title="Trunks & PBXs" action={<Link to="/endpoints" className="text-xs text-accent hover:underline">Manage</Link>}>
          {d?.endpoints.length ? (
            <ul className="divide-y divide-line">
              {d.endpoints.map((e) => (
                <li key={e.id} className="flex items-center justify-between py-2 text-sm">
                  <span className="truncate">{e.name} <span className="text-xs text-ink-2">{e.kind === 'pbx' ? 'PBX' : 'Carrier'}</span></span>
                  <StatusBadge state={e.state || 'unknown'} />
                </li>
              ))}
            </ul>
          ) : <p className="text-sm text-ink-2">No trunks yet. <Link className="text-accent" to="/endpoints">Add your first one.</Link></p>}
        </Card>

        <Card title="Calls by trunk, 24h">
          {d?.traffic.length ? (
            <BarList rows={d.traffic.slice(0, 8).map((t) => ({ label: names.get(t.endpoint) ?? `#${t.endpoint}`, value: t.calls, sub: `${fmtNum(t.minutes, 0)} min` }))} unit=" calls" />
          ) : <p className="text-sm text-ink-2">No calls in the last 24 hours.</p>}
        </Card>

        <Card title="System">
          {live && (
            <div className="space-y-3.5">
              <Meter label="CPU" value={live.cpu} />
              <Meter label={`Memory (${fmtNum(live.mem_total_mb / 1024, 1)} GB)`} value={live.mem} />
              <Meter label="Disk" value={live.disk} warnAt={80} />
              <div className="grid grid-cols-2 gap-2 pt-1 text-sm">
                <div><div className="text-xs text-ink-2">Network in</div><div className="tabular">{fmtNum(live.net_rx_mbps, 2)} Mbit/s</div></div>
                <div><div className="text-xs text-ink-2">Network out</div><div className="tabular">{fmtNum(live.net_tx_mbps, 2)} Mbit/s</div></div>
              </div>
            </div>
          )}
        </Card>
      </div>

      <div className="mt-3">
        <Card title="Security, last 24h" action={<Link to="/security" className="text-xs text-accent hover:underline">Details</Link>}>
          <div className="flex flex-wrap gap-x-8 gap-y-3 text-sm">
            <div><div className="text-xs text-ink-2">Blocked addresses</div><div className="tabular text-lg font-semibold">{d?.blocked ?? 0}</div></div>
            {live && Object.entries(live.rejected).filter(([, v]) => v > 0).map(([k, v]) => (
              <div key={k}><div className="text-xs text-ink-2 capitalize">{k} rejects</div><div className="tabular text-lg font-semibold">{fmtNum(v)}</div></div>
            ))}
          </div>
          {d?.top_offenders.length ? (
            <ul className="mt-4 divide-y divide-line text-sm">
              {d.top_offenders.map((o) => (
                <li key={o.ip} className="flex items-center justify-between py-1.5">
                  <span className="flex items-center gap-2 font-mono text-xs"><ShieldAlert className="size-3.5 text-serious" />{o.ip}</span>
                  <span className="text-xs text-ink-2">{o.count} events · {o.reasons} · {fmtAgo(o.last_ts)}</span>
                </li>
              ))}
            </ul>
          ) : null}
        </Card>
      </div>
    </>
  )
}
