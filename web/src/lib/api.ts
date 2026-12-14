export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    credentials: 'same-origin',
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  let data: unknown = null
  try { data = text ? JSON.parse(text) : null } catch { data = text }
  if (!res.ok) {
    const msg = (data && typeof data === 'object' && 'error' in data) ? String((data as { error: string }).error) : res.statusText
    if (res.status === 401 && !path.startsWith('/api/login')) window.dispatchEvent(new Event('sbc:logout'))
    throw new ApiError(res.status, msg)
  }
  return data as T
}

export const api = {
  get: <T>(p: string) => request<T>('GET', p),
  post: <T>(p: string, b?: unknown) => request<T>('POST', p, b ?? {}),
  put: <T>(p: string, b: unknown) => request<T>('PUT', p, b),
  del: <T>(p: string) => request<T>('DELETE', p),
}

export type User = { id: number; username: string; role: 'admin' | 'viewer'; created_at: number }

export type Endpoint = {
  id: number
  name: string
  kind: 'carrier' | 'pbx'
  host: string
  port: number
  transport: 'udp' | 'tcp' | 'tls'
  network: 'pub' | 'priv'
  media: 'rtp' | 'srtp'
  allowed_ips: string[]
  max_calls: number
  cps: number
  strip: number
  prefix: string
  auth_user: string
  auth_pass?: string
  register: boolean
  register_expiry: number
  probe: boolean
  enabled: boolean
  description: string
  has_password?: boolean
  state?: string
  reg_state?: string
  active_calls?: number
}

export type Destination = { endpoint: number; weight: number }
export type Route = {
  id: number
  name: string
  priority: number
  prefix: string
  sources: number[]
  destinations: Destination[]
  strategy: 'failover' | 'balance'
  enabled: boolean
  description: string
}

export type ApplyResult = { ts: number; ok: boolean; restarted: boolean; reloaded: string[] | null; warnings: string[] | null; error?: string }

export type Snapshot = {
  ts: number
  opensips_up: boolean
  rtpengine_up: boolean
  active_calls: number
  cps: number
  sip_rps: number
  rejected_ps: number
  media_sessions: number
  media_pps: number
  media_mbps: number
  cpu: number
  mem: number
  mem_total_mb: number
  disk: number
  load1: number
  net_rx_mbps: number
  net_tx_mbps: number
  uptime_s: number
  rejected: Record<string, number>
}

export type Summary = { total: number; answered: number; asr: number; acd: number; avg_mos: number; total_minutes: number }
export type Traffic = { endpoint: number; calls: number; answered: number; minutes: number }
export type Offender = { ip: string; count: number; last_ts: number; reasons: string }

export type Dashboard = {
  live: Snapshot
  last_24h: Summary
  last_hour: Summary
  traffic: Traffic[]
  endpoints: { id: number; name: string; kind: string; state: string }[]
  top_offenders: Offender[]
  blocked: number
}

export type Point = { t: number; v: number }

export type CDR = {
  id: number
  callid: string
  start_ts: number
  setup_s: number
  duration_ms: number
  code: number
  reason: string
  status: 'answered' | 'failed' | 'cancelled'
  src_ep: number | null
  dst_ep: number | null
  caller: string
  callee: string
  src_ip: string
  dst_uri: string
  mos: number | null
  hangup_by: string
}

export type ActiveCall = { callid: string; from: string; to: string; state: string; start: number; src_ep: string; dst_ep: string; duration_s: number }

export type TraceSummary = { callid: string; first_us: number; last_us: number; count: number; from_user: string; to_user: string; method: string; final: number }
export type SIPMessage = { id: number; ts_us: number; callid: string; src: string; dst: string; proto: string; first_line: string; method: string; status: number; raw: string }

export type Block = { id: number; cidr: string; reason: string; created_at: number; expires_at: number }
export type SecurityEvent = { id: number; ts: number; ip: string; reason: string; method: string; ua: string; ruri: string }

export type Settings = {
  sip_ip: string
  public_ip: string
  public_port: number
  private_port: number
  tcp: boolean
  tls: boolean
  tls_port: number
  tls_cert: string
  tls_key: string
  rtp_min: number
  rtp_max: number
  ring_timeout: number
  max_call_duration: number
  user_agent: string
  pike_window: number
  pike_requests: number
  scanner_regex: string
  autoban: boolean
  autoban_threshold: number
  autoban_window: number
  autoban_duration: number
  log_level: number
  cdr_days: number
  trace_hours: number
  sample_days: number
  security_updates: boolean
  update_url: string
  update_auto_install: boolean
}

export type UpdateStatus = {
  state: 'idle' | 'verifying' | 'installing' | 'checking' | 'rolling_back' | 'done' | 'failed' | 'rolled_back'
  version?: string
  message?: string
  started?: string
  finished?: string
  changed?: string[]
  reboot_required?: boolean
  log?: string[]
}

export type Updates = {
  appliance: boolean
  version: string
  queued: boolean
  status: UpdateStatus
  security: { last_run: string; ok: boolean; upgraded: string[] | null; reboot_required: boolean; message?: string } | null
  online: { latest?: { version: string; published: string; size: number }; available: boolean; error?: string; checked?: string; busy: boolean }
}

export type Status = {
  version: string
  opensips_version: string
  opensips_up: boolean
  rtpengine_up: boolean
  config: { state: string; message?: string; ts?: number }
  last_apply: ApplyResult
  sip_ip: string
  public_ip: string
  uptime_s: number
  mem_total_mb: number
  disk: number
}
