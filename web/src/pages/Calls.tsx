import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Download, PhoneCall, PhoneIncoming, Search } from 'lucide-react'
import { api, type ActiveCall, type CDR, type Endpoint } from '../lib/api'
import { fmtDateTime, fmtDuration } from '../lib/format'
import { Button, Card, Empty, Input, PageHeader, Select, cx, usePoll } from '../components/ui'

function StatusText({ c }: { c: CDR }) {
  const tone = c.status === 'answered' ? 'text-good-ink' : c.status === 'cancelled' ? 'text-ink-2' : 'text-critical'
  const label = c.status === 'answered' ? 'Answered' : c.status === 'cancelled' ? 'Cancelled' : 'Failed'
  return <span className={cx('text-xs font-medium', tone)}>{label}{c.status !== 'answered' && <span className="font-normal text-ink-2"> · {c.code} {c.reason}</span>}</span>
}

export function Calls() {
  const [q, setQ] = useState('')
  const [query, setQuery] = useState('')
  const [status, setStatus] = useState('')
  const [page, setPage] = useState(0)
  const limit = 50
  const { data: active } = usePoll(() => api.get<ActiveCall[]>('/api/calls/active'), 3000)
  const { data: eps } = usePoll(() => api.get<Endpoint[]>('/api/endpoints'), 0)
  const params = `q=${encodeURIComponent(query)}&status=${status}&limit=${limit}&offset=${page * limit}`
  const { data: hist } = usePoll(() => api.get<{ total: number; rows: CDR[] }>(`/api/cdrs?${params}`), 10000, [params])
  const name = (id: number | string | null) => (id == null || id === '' ? '–' : eps?.find((e) => e.id === Number(id))?.name ?? `#${id}`)

  return (
    <>
      <PageHeader title="Calls" subtitle="Calls in progress and the call history." />
      <Card title={`In progress (${active?.length ?? 0})`}>
        {!active?.length ? (
          <p className="text-sm text-ink-2">No calls right now.</p>
        ) : (
          <div className="-mx-5 -my-2 overflow-x-auto">
            <table className="w-full text-sm">
              <thead><tr className="text-left text-xs text-ink-2"><th className="px-5 py-2 font-medium">From</th><th className="px-3 py-2 font-medium">To</th><th className="px-3 py-2 font-medium">Route</th><th className="px-3 py-2 font-medium">State</th><th className="px-5 py-2 text-right font-medium">Duration</th></tr></thead>
              <tbody className="divide-y divide-line">
                {active.map((c) => (
                  <tr key={c.callid}>
                    <td className="px-5 py-2.5 font-mono text-xs">{c.from.replace(/^sips?:/, '')}</td>
                    <td className="px-3 py-2.5 font-mono text-xs">{c.to.replace(/^sips?:/, '')}</td>
                    <td className="px-3 py-2.5 text-xs">{name(c.src_ep)} → {name(c.dst_ep)}</td>
                    <td className="px-3 py-2.5"><span className={cx('inline-flex items-center gap-1.5 text-xs', c.state === 'connected' ? 'text-good-ink' : 'text-ink-2')}><span className={cx('size-1.5 rounded-full', c.state === 'connected' ? 'bg-good animate-pulse' : 'bg-[var(--axis)]')} />{c.state}</span></td>
                    <td className="tabular px-5 py-2.5 text-right">{fmtDuration(c.duration_s)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <div className="mt-6 mb-3 flex flex-wrap items-center gap-2">
        <form onSubmit={(e) => { e.preventDefault(); setPage(0); setQuery(q) }} className="relative w-72">
          <Search className="absolute top-2.5 left-2.5 size-4 text-ink-2" />
          <Input className="pl-8" placeholder="Search number, IP or Call-ID" value={q} onChange={(e) => setQ(e.target.value)} />
        </form>
        <div className="w-40"><Select value={status} onChange={(v) => { setPage(0); setStatus(v) }} options={[{ value: '', label: 'All calls' }, { value: 'answered', label: 'Answered' }, { value: 'failed', label: 'Failed' }, { value: 'cancelled', label: 'Cancelled' }]} /></div>
        <div className="flex-1" />
        <a href={`/api/cdrs?${params.replace(/limit=\d+/, 'limit=500')}&format=csv`}><Button icon={<Download className="size-4" />}>Export CSV</Button></a>
      </div>
      <Card>
        {hist && !hist.rows.length ? (
          <Empty icon={<PhoneIncoming className="size-5" />} title="No calls found">Calls appear here as soon as they end.</Empty>
        ) : (
          <div className="-mx-5 -my-5 overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="border-b border-line"><tr className="text-left text-xs text-ink-2">
                <th className="px-5 py-2.5 font-medium">Time</th><th className="px-3 py-2.5 font-medium">From</th><th className="px-3 py-2.5 font-medium">To</th>
                <th className="px-3 py-2.5 font-medium">Route</th><th className="px-3 py-2.5 font-medium">Result</th><th className="px-3 py-2.5 text-right font-medium">Duration</th>
                <th className="px-3 py-2.5 text-right font-medium">MOS</th><th className="px-5 py-2.5" />
              </tr></thead>
              <tbody className="divide-y divide-line">
                {(hist?.rows ?? []).map((c) => (
                  <tr key={c.id} className="hover:bg-surface-2/50">
                    <td className="px-5 py-2.5 whitespace-nowrap text-ink-2">{fmtDateTime(c.start_ts)}</td>
                    <td className="px-3 py-2.5 font-mono text-xs">{c.caller}<div className="text-ink-2">{c.src_ip}</div></td>
                    <td className="px-3 py-2.5 font-mono text-xs">{c.callee}</td>
                    <td className="px-3 py-2.5 text-xs">{name(c.src_ep)} → {name(c.dst_ep)}</td>
                    <td className="px-3 py-2.5"><StatusText c={c} /></td>
                    <td className="tabular px-3 py-2.5 text-right">{c.status === 'answered' ? fmtDuration(c.duration_ms / 1000) : '–'}</td>
                    <td className="tabular px-3 py-2.5 text-right">{c.mos != null ? c.mos.toFixed(1) : '–'}</td>
                    <td className="px-5 py-2.5 text-right"><Link to={`/trace/${encodeURIComponent(c.callid)}`} className="text-xs text-accent hover:underline">Trace</Link></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
      {hist && hist.total > limit && (
        <div className="mt-3 flex items-center justify-end gap-2 text-sm text-ink-2">
          {page * limit + 1}–{Math.min(hist.total, (page + 1) * limit)} of {hist.total}
          <Button disabled={page === 0} onClick={() => setPage(page - 1)}>Previous</Button>
          <Button disabled={(page + 1) * limit >= hist.total} onClick={() => setPage(page + 1)}>Next</Button>
        </div>
      )}
      <p className="mt-3 flex items-center gap-1.5 text-xs text-ink-2"><PhoneCall className="size-3.5" />MOS (call quality, 1 to 5) needs RTCP from the phones; it shows “–” when they don’t send it.</p>
    </>
  )
}
