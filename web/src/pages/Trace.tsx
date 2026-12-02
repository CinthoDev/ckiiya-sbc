import { useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, ArrowLeftRight, Search } from 'lucide-react'
import { api, type SIPMessage, type Status, type TraceSummary } from '../lib/api'
import { fmtDateTime } from '../lib/format'
import { Card, Empty, Input, PageHeader, cx, usePoll } from '../components/ui'

function codeTone(m: SIPMessage) {
  if (!m.status) return 'var(--ink)'
  if (m.status < 200) return 'var(--ink-2)'
  if (m.status < 300) return 'var(--good-ink)'
  return 'var(--critical)'
}

/** Ladder diagram: one column per host, one arrow per SIP message. */
function Ladder({ msgs, sbcIPs, onPick, picked }: { msgs: SIPMessage[]; sbcIPs: string[]; onPick: (i: number) => void; picked: number }) {
  // The SBC's sockets (public and private port) collapse into one column.
  const isSbc = (a: string) => sbcIPs.some((ip) => a.startsWith(ip + ':'))
  const col = (a: string) => (isSbc(a) ? 'SBC' : a)
  const hosts = useMemo(() => {
    const h: string[] = []
    for (const m of msgs) for (const a of [m.src, m.dst]) if (!h.includes(col(a))) h.push(col(a))
    const caller = msgs[0] && !isSbc(msgs[0].src) ? [msgs[0].src] : []
    const right = h.filter((a) => a !== 'SBC' && !caller.includes(a))
    return [...caller, ...(h.includes('SBC') ? ['SBC'] : []), ...right]
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [msgs, sbcIPs.join()])
  const colW = 190, rowH = 34, top = 44
  const width = Math.max(hosts.length * colW, 400)
  const x = (a: string) => hosts.indexOf(col(a)) * colW + colW / 2
  const t0 = msgs[0]?.ts_us ?? 0

  return (
    <div className="overflow-x-auto">
      <svg width={width} height={top + msgs.length * rowH + 10} className="block">
        {hosts.map((h) => (
          <g key={h}>
            <text x={x(h)} y={16} textAnchor="middle" fontSize={12} fontWeight={600} fill="var(--ink)">{h === 'SBC' ? 'SBC' : 'Peer'}</text>
            <text x={x(h)} y={31} textAnchor="middle" fontSize={11} fill="var(--ink-2)" fontFamily="var(--font-mono)">{h === 'SBC' ? sbcIPs.join(' / ') : h}</text>
            <line x1={x(h)} x2={x(h)} y1={top - 6} y2={top + msgs.length * rowH} stroke="var(--line)" strokeWidth={2} />
          </g>
        ))}
        <defs>
          <marker id="arr" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0,0L10,5L0,10z" fill="context-stroke" /></marker>
        </defs>
        {msgs.map((m, i) => {
          const y = top + i * rowH + rowH / 2
          const x1 = x(m.src), x2 = x(m.dst)
          const label = m.status ? m.first_line.replace(/^SIP\/2\.0 /, '') : m.method
          const c = codeTone(m)
          return (
            <g key={m.id} onClick={() => onPick(i)} className="cursor-pointer">
              <rect x={0} y={y - rowH / 2} width={width} height={rowH} fill={picked === i ? 'var(--surface-2)' : 'transparent'} />
              <line x1={x1} x2={x2 + (x2 > x1 ? -3 : 3)} y1={y + 6} y2={y + 6} stroke={c} strokeWidth={1.5} markerEnd="url(#arr)" />
              <text x={(x1 + x2) / 2} y={y} textAnchor="middle" fontSize={12} fontWeight={500} fill={c}>{label.length > 28 ? label.slice(0, 27) + '…' : label}</text>
              <text x={4} y={y + 4} fontSize={10} fill="var(--ink-2)" className="tabular">+{((m.ts_us - t0) / 1000).toFixed(0)}ms</text>
            </g>
          )
        })}
      </svg>
    </div>
  )
}

function TraceDetail({ callid }: { callid: string }) {
  const { data: msgs } = usePoll(() => api.get<SIPMessage[]>(`/api/traces/${encodeURIComponent(callid)}`), 0, [callid])
  const { data: status } = usePoll(() => api.get<Status>('/api/status'), 0)
  const [picked, setPicked] = useState(0)
  const sbcIPs = [status?.sip_ip, status?.public_ip].filter(Boolean) as string[]
  const m = msgs?.[picked]
  return (
    <>
      <PageHeader title="Call flow" subtitle={callid} actions={<Link to="/trace" className="flex items-center gap-1 text-sm text-accent"><ArrowLeft className="size-4" />All traces</Link>} />
      {msgs && !msgs.length ? <Card><Empty icon={<ArrowLeftRight className="size-5" />} title="No messages for this call">Traces are kept for a limited time (see Settings).</Empty></Card> : (
        <div className="grid gap-3 xl:grid-cols-[minmax(0,1fr)_minmax(0,0.9fr)]">
          <Card title="Ladder">{msgs && <Ladder msgs={msgs} sbcIPs={sbcIPs} picked={picked} onPick={setPicked} />}</Card>
          <Card title={m ? `${m.src} → ${m.dst}` : 'Message'}>
            {m && <pre className="max-h-[70vh] overflow-auto rounded-lg bg-surface-2 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap break-all">{m.raw}</pre>}
          </Card>
        </div>
      )}
      <p className="mt-3 text-xs text-ink-2">Messages leaving the SBC are shown as OpenSIPS built them, before topology hiding rewrote Call-ID and contact details on the wire.</p>
    </>
  )
}

export function Trace() {
  const { callid } = useParams()
  const nav = useNavigate()
  const [q, setQ] = useState('')
  const [query, setQuery] = useState('')
  const { data } = usePoll(() => api.get<TraceSummary[]>(`/api/traces?q=${encodeURIComponent(query)}`), callid ? 0 : 10000, [query, callid])
  if (callid) return <TraceDetail callid={callid} />
  return (
    <>
      <PageHeader title="SIP trace" subtitle="Every SIP message of every call, kept for a limited time. Click a call to see its flow." />
      <form onSubmit={(e) => { e.preventDefault(); setQuery(q) }} className="relative mb-3 w-80">
        <Search className="absolute top-2.5 left-2.5 size-4 text-ink-2" />
        <Input className="pl-8" placeholder="Search number or Call-ID" value={q} onChange={(e) => setQ(e.target.value)} />
      </form>
      <Card>
        {data && !data.length ? <Empty icon={<ArrowLeftRight className="size-5" />} title="No traces yet">Make a call through the SBC and it will show up here.</Empty> : (
          <div className="-mx-5 -my-5 overflow-x-auto">
            <table className="w-full text-sm">
              <thead className="border-b border-line"><tr className="text-left text-xs text-ink-2"><th className="px-5 py-2.5 font-medium">Time</th><th className="px-3 py-2.5 font-medium">From</th><th className="px-3 py-2.5 font-medium">To</th><th className="px-3 py-2.5 font-medium">Result</th><th className="px-3 py-2.5 text-right font-medium">Messages</th><th className="px-5 py-2.5 font-medium">Call-ID</th></tr></thead>
              <tbody className="divide-y divide-line">
                {(data ?? []).map((t) => (
                  <tr key={t.callid} onClick={() => nav(`/trace/${encodeURIComponent(t.callid)}`)} className="cursor-pointer hover:bg-surface-2/50">
                    <td className="px-5 py-2.5 whitespace-nowrap text-ink-2">{fmtDateTime(t.first_us / 1e6)}</td>
                    <td className="px-3 py-2.5 font-mono text-xs">{t.from_user}</td>
                    <td className="px-3 py-2.5 font-mono text-xs">{t.to_user}</td>
                    <td className={cx('px-3 py-2.5 text-xs font-medium', t.final >= 300 ? 'text-critical' : t.final >= 200 ? 'text-good-ink' : 'text-ink-2')}>{t.method} {t.final ? `→ ${t.final}` : ''}</td>
                    <td className="tabular px-3 py-2.5 text-right">{t.count}</td>
                    <td className="max-w-64 truncate px-5 py-2.5 font-mono text-xs text-ink-2">{t.callid}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </>
  )
}
