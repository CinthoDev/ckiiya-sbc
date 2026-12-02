import { useEffect, useMemo, useRef, useState } from 'react'
import type { Point } from '../lib/api'
import { fmtNum } from '../lib/format'

function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [w, setW] = useState(600)
  useEffect(() => {
    if (!ref.current) return
    const ro = new ResizeObserver(([e]) => setW(Math.max(200, e.contentRect.width)))
    ro.observe(ref.current)
    return () => ro.disconnect()
  }, [])
  return { ref, w }
}

function niceMax(v: number) {
  if (v <= 0) return 1
  const p = Math.pow(10, Math.floor(Math.log10(v)))
  const n = v / p
  const step = n <= 1 ? 1 : n <= 2 ? 2 : n <= 2.5 ? 2.5 : n <= 5 ? 5 : 10
  return step * p
}

function timeLabel(t: number, span: number) {
  const d = new Date(t * 1000)
  if (span > 2 * 86400) return d.toLocaleDateString([], { month: 'short', day: 'numeric' })
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

/**
 * Single-series time chart: one measure, one axis. 2px line over a faint
 * area, recessive grid, crosshair + tooltip on hover. The card title names
 * the series, so there is no legend box.
 */
export function TimeChart({ points, unit = '', digits = 1, height = 160, from, to, label }: {
  points: Point[]
  unit?: string
  digits?: number
  height?: number
  from: number
  to: number
  label: string
}) {
  const { ref, w } = useWidth<HTMLDivElement>()
  const [hover, setHover] = useState<number | null>(null)
  const padL = 40, padR = 8, padT = 8, padB = 22
  const iw = w - padL - padR, ih = height - padT - padB
  const max = useMemo(() => niceMax(Math.max(0, ...points.map((p) => p.v)) * 1.1), [points])
  const x = (t: number) => padL + ((t - from) / Math.max(1, to - from)) * iw
  const y = (v: number) => padT + ih - (v / max) * ih

  // Break the line where samples are missing (service down / no data).
  const gap = points.length > 1 ? Math.max(30, (points[1].t - points[0].t) * 2.5) : 60
  const segments: Point[][] = []
  for (const p of points) {
    const last = segments[segments.length - 1]
    if (!last || p.t - last[last.length - 1].t > gap) segments.push([p])
    else last.push(p)
  }
  const line = (seg: Point[]) => seg.map((p, i) => `${i ? 'L' : 'M'}${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join('')
  const area = (seg: Point[]) => `${line(seg)}L${x(seg[seg.length - 1].t).toFixed(1)},${y(0)}L${x(seg[0].t).toFixed(1)},${y(0)}Z`

  const ticks = [0, max / 2, max]
  const xticks = Array.from({ length: 5 }, (_, i) => from + ((to - from) * i) / 4)

  const onMove = (e: React.MouseEvent<SVGRectElement>) => {
    if (!points.length) return
    const r = e.currentTarget.getBoundingClientRect()
    const t = from + ((e.clientX - r.left) / r.width) * (to - from)
    let best = 0
    for (let i = 1; i < points.length; i++) if (Math.abs(points[i].t - t) < Math.abs(points[best].t - t)) best = i
    setHover(best)
  }
  const hp = hover != null ? points[hover] : null

  return (
    <div ref={ref} className="relative select-none" role="img" aria-label={`${label} over time`}>
      <svg width={w} height={height} className="block overflow-visible">
        {ticks.map((t) => (
          <g key={t}>
            <line x1={padL} x2={w - padR} y1={y(t)} y2={y(t)} stroke="var(--line)" strokeWidth={1} />
            <text x={padL - 6} y={y(t) + 3.5} textAnchor="end" fontSize={10.5} fill="var(--ink-2)" className="tabular">{fmtNum(t, t < 10 && t % 1 ? 1 : 0)}</text>
          </g>
        ))}
        <line x1={padL} x2={w - padR} y1={y(0)} y2={y(0)} stroke="var(--axis)" strokeWidth={1} />
        {xticks.map((t, i) => (
          <text key={i} x={x(t)} y={height - 5} textAnchor={i === 0 ? 'start' : i === 4 ? 'end' : 'middle'} fontSize={10.5} fill="var(--ink-2)">{timeLabel(t, to - from)}</text>
        ))}
        {segments.map((s, i) => (
          <g key={i}>
            <path d={area(s)} fill="var(--series-1)" opacity={0.1} />
            <path d={line(s)} fill="none" stroke="var(--series-1)" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          </g>
        ))}
        {hp && (
          <g pointerEvents="none">
            <line x1={x(hp.t)} x2={x(hp.t)} y1={padT} y2={y(0)} stroke="var(--axis)" strokeWidth={1} />
            <circle cx={x(hp.t)} cy={y(hp.v)} r={4.5} fill="var(--series-1)" stroke="var(--surface)" strokeWidth={2} />
          </g>
        )}
        <rect x={padL} y={padT} width={iw} height={ih} fill="transparent" onMouseMove={onMove} onMouseLeave={() => setHover(null)} />
      </svg>
      {!points.length && <div className="absolute inset-0 flex items-center justify-center text-xs text-ink-2">No data yet</div>}
      {hp && (
        <div
          className="pointer-events-none absolute z-10 rounded-md bg-surface px-2.5 py-1.5 text-xs shadow-lg ring-1 ring-[var(--ring)]"
          style={{ left: Math.min(x(hp.t) + 10, w - 140), top: 4 }}
        >
          <div className="text-ink-2">{new Date(hp.t * 1000).toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' })}</div>
          <div className="tabular font-semibold text-ink">{fmtNum(hp.v, digits)}{unit}</div>
        </div>
      )}
    </div>
  )
}

/** Horizontal bars for a ranked list (e.g. calls per trunk). Magnitude = one hue. */
export function BarList({ rows, unit = '' }: { rows: { label: string; value: number; sub?: string }[]; unit?: string }) {
  const max = Math.max(1, ...rows.map((r) => r.value))
  const [hover, setHover] = useState<number | null>(null)
  return (
    <ul className="space-y-3">
      {rows.map((r, i) => (
        <li key={r.label} onMouseEnter={() => setHover(i)} onMouseLeave={() => setHover(null)} className="group">
          <div className="mb-1 flex items-baseline justify-between gap-2 text-sm">
            <span className="truncate text-ink">{r.label}</span>
            <span className="tabular shrink-0 text-ink-2">{fmtNum(r.value)}{unit}{hover === i && r.sub ? ` · ${r.sub}` : ''}</span>
          </div>
          <div className="h-2 w-full rounded-full bg-surface-2">
            <div className="h-2 rounded-full bg-[var(--series-1)] transition-[width]" style={{ width: `${Math.max(2, (r.value / max) * 100)}%` }} />
          </div>
        </li>
      ))}
    </ul>
  )
}

/** A meter for a percentage (CPU, memory, disk). Status color only past thresholds, with a text label. */
export function Meter({ label, value, warnAt = 70, critAt = 90 }: { label: string; value: number; warnAt?: number; critAt?: number }) {
  const state = value >= critAt ? 'critical' : value >= warnAt ? 'serious' : 'series-1'
  const word = value >= critAt ? 'High' : value >= warnAt ? 'Elevated' : ''
  return (
    <div>
      <div className="mb-1 flex items-baseline justify-between text-sm">
        <span className="text-ink-2">{label}</span>
        <span className="tabular font-medium">{fmtNum(value, 0)}%{word && <span className="ml-1.5 text-xs text-ink-2">{word}</span>}</span>
      </div>
      <div className="h-1.5 w-full rounded-full bg-surface-2">
        <div className="h-1.5 rounded-full" style={{ width: `${Math.min(100, Math.max(1, value))}%`, background: `var(--${state})` }} />
      </div>
    </div>
  )
}
