// Ckiiya SBC logo, from the brand guide (v0.1). Ink and dot colors follow the theme.

/** The listening "c" symbol: a coral ring (the protected zone) around the inner dot. */
export function Mark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 100 100" className={className} aria-hidden="true">
      <path d="M65.3 27A30 30 0 1 0 65.3 73" fill="none" stroke="var(--logo-ink)" strokeWidth="14" strokeLinecap="round" />
      <circle cx="46" cy="50" r="13" fill="none" stroke="#ff5b3a" strokeWidth="3.5" />
      <circle cx="46" cy="50" r="6.5" fill="#ff5b3a" />
      <circle cx="79" cy="50" r="8.5" fill="#ff5b3a" />
    </svg>
  )
}

/** The "ckiiya" wordmark. */
export function Wordmark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 4 240 102" className={className} role="img" aria-label="Ckiiya">
      <g transform="translate(6 0)" fill="none" stroke="var(--logo-ink)" strokeWidth="11" strokeLinecap="round" strokeLinejoin="round">
        <path d="M39.1 45.9A20 20 0 1 0 39.1 74.1" />
        <path d="M58 14V80M82 40L58 64M67 55L84 80" />
        <path d="M100 42V80M118 42V80" />
        <path d="M134 40L151 79M168 40L142 100" />
        <circle cx="204" cy="60" r="20" />
        <path d="M224 40V80" />
        <circle cx="100" cy="21" r="7" fill="var(--logo-dot)" stroke="none" />
        <circle cx="118" cy="21" r="7" fill="var(--logo-dot)" stroke="none" />
      </g>
    </svg>
  )
}

/** Wordmark plus the SBC pill: the full product lockup. */
export function Lockup({ size = 22 }: { size?: number }) {
  return (
    <div className="flex items-center gap-2" style={{ height: size }}>
      <Wordmark className="h-full w-auto" />
      <span
        className="font-display font-bold leading-none text-[var(--logo-pill)]"
        style={{ fontSize: size * 0.5, border: '1.5px solid currentColor', borderRadius: '.32em', padding: '.14em .3em .16em', marginTop: size * 0.12 }}
      >
        SBC
      </span>
    </div>
  )
}
