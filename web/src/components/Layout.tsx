import { NavLink, Outlet } from 'react-router-dom'
import { Activity, ArrowLeftRight, Gauge, LogOut, Moon, PhoneCall, Server, Settings, Shield, Sun, Waypoints } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api, type Status, type User } from '../lib/api'
import { cx } from './ui'

const nav = [
  { to: '/', label: 'Dashboard', icon: Gauge, end: true },
  { to: '/calls', label: 'Calls', icon: PhoneCall },
  { to: '/endpoints', label: 'Trunks & PBXs', icon: Server },
  { to: '/routes', label: 'Routing', icon: Waypoints },
  { to: '/trace', label: 'SIP trace', icon: ArrowLeftRight },
  { to: '/security', label: 'Security', icon: Shield },
  { to: '/settings', label: 'Settings', icon: Settings },
]

export function useTheme() {
  const [theme, setTheme] = useState<'light' | 'dark'>(() => {
    const saved = localStorage.getItem('sbc-theme')
    if (saved === 'light' || saved === 'dark') return saved
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
  })
  useEffect(() => {
    document.documentElement.dataset.theme = theme
    localStorage.setItem('sbc-theme', theme)
  }, [theme])
  return { theme, toggle: () => setTheme((t) => (t === 'dark' ? 'light' : 'dark')) }
}

function Health() {
  const [s, setS] = useState<Status | null>(null)
  useEffect(() => {
    const load = () => api.get<Status>('/api/status').then(setS).catch(() => {})
    load()
    const t = setInterval(load, 15000)
    return () => clearInterval(t)
  }, [])
  if (!s) return null
  const items = [
    { name: 'SIP', ok: s.opensips_up && s.config.state !== 'invalid' },
    { name: 'Media', ok: s.rtpengine_up },
  ]
  return (
    <div className="space-y-1.5 px-3 text-xs">
      {items.map((i) => (
        <div key={i.name} className="flex items-center gap-2 text-ink-2">
          <span className={cx('size-2 rounded-full', i.ok ? 'bg-good' : 'bg-critical')} />
          {i.name} {i.ok ? 'running' : 'down'}
        </div>
      ))}
      {s.config.state === 'invalid' && <div className="text-critical">Last config was rejected. See Settings.</div>}
      <div className="pt-1 text-ink-2/70">v{s.version}{s.opensips_version && ` · ${s.opensips_version.replace(/^OpenSIPS \(([\d.]+).*$/, 'OpenSIPS $1')}`}</div>
    </div>
  )
}

export function Layout({ user, onLogout }: { user: User; onLogout: () => void }) {
  const { theme, toggle } = useTheme()
  return (
    <div className="flex min-h-full">
      <aside className="sticky top-0 hidden h-screen w-60 shrink-0 flex-col border-r border-line bg-surface md:flex">
        <div className="flex items-center gap-2.5 px-5 py-5">
          <div className="flex size-8 items-center justify-center rounded-lg bg-accent text-white"><Activity className="size-4.5" /></div>
          <div>
            <div className="text-sm font-semibold leading-tight">OpenSBC</div>
            <div className="text-xs text-ink-2">Session Border Controller</div>
          </div>
        </div>
        <nav className="flex-1 space-y-0.5 px-3">
          {nav.map((n) => (
            <NavLink
              key={n.to}
              to={n.to}
              end={n.end}
              className={({ isActive }) => cx('flex items-center gap-2.5 rounded-lg px-3 py-2 text-sm transition', isActive ? 'bg-accent/10 font-medium text-accent' : 'text-ink-2 hover:bg-surface-2 hover:text-ink')}
            >
              <n.icon className="size-4" />
              {n.label}
            </NavLink>
          ))}
        </nav>
        <div className="space-y-3 border-t border-line py-4">
          <Health />
          <div className="flex items-center justify-between px-3">
            <span className="truncate text-xs text-ink-2">{user.username} · {user.role}</span>
            <div className="flex gap-1">
              <button onClick={toggle} className="rounded-md p-1.5 text-ink-2 hover:bg-surface-2" aria-label="Toggle dark mode">{theme === 'dark' ? <Sun className="size-4" /> : <Moon className="size-4" />}</button>
              <button onClick={onLogout} className="rounded-md p-1.5 text-ink-2 hover:bg-surface-2" aria-label="Log out"><LogOut className="size-4" /></button>
            </div>
          </div>
        </div>
      </aside>
      <div className="min-w-0 flex-1">
        <header className="sticky top-0 z-30 flex items-center gap-1 overflow-x-auto border-b border-line bg-surface px-3 py-2 md:hidden">
          {nav.map((n) => (
            <NavLink key={n.to} to={n.to} end={n.end} className={({ isActive }) => cx('flex shrink-0 items-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs', isActive ? 'bg-accent/10 text-accent' : 'text-ink-2')}>
              <n.icon className="size-3.5" />{n.label}
            </NavLink>
          ))}
        </header>
        <main className="mx-auto max-w-7xl p-5 md:p-8">
          <Outlet context={{ user }} />
        </main>
      </div>
    </div>
  )
}
