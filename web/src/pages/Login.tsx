import { useState } from 'react'
import { Activity } from 'lucide-react'
import { api, type User } from '../lib/api'
import { Button, ErrorNote, Field, Input } from '../components/ui'
import { useTheme } from '../components/Layout'

export function Login({ setup, onLogin }: { setup: boolean; onLogin: (u: User) => void }) {
  useTheme()
  const [username, setUsername] = useState(setup ? 'admin' : '')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setErr('')
    if (setup && password !== confirm) return setErr('The passwords do not match.')
    setBusy(true)
    try {
      onLogin(await api.post<User>(setup ? '/api/setup' : '/api/login', { username, password }))
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex min-h-full items-center justify-center p-6">
      <form onSubmit={submit} className="w-full max-w-sm rounded-2xl bg-surface p-8 shadow-xl ring-1 ring-[var(--ring)]">
        <div className="mb-6 flex items-center gap-3">
          <div className="flex size-10 items-center justify-center rounded-xl bg-accent text-white"><Activity className="size-5" /></div>
          <div>
            <h1 className="text-lg font-semibold leading-tight">OpenSBC</h1>
            <p className="text-sm text-ink-2">{setup ? 'Create the first administrator' : 'Sign in to continue'}</p>
          </div>
        </div>
        <ErrorNote>{err}</ErrorNote>
        <div className="space-y-4">
          <Field label="Username"><Input autoFocus autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value)} required /></Field>
          <Field label="Password" hint={setup ? 'At least 10 characters.' : undefined}>
            <Input type="password" autoComplete={setup ? 'new-password' : 'current-password'} value={password} onChange={(e) => setPassword(e.target.value)} required />
          </Field>
          {setup && <Field label="Confirm password"><Input type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required /></Field>}
          <Button variant="primary" className="w-full justify-center" busy={busy} type="submit">{setup ? 'Create account' : 'Sign in'}</Button>
        </div>
      </form>
    </div>
  )
}
