import { useEffect, useState } from 'react'

const BOOT_LINES = [
  { text: 'linking open-meteo forecast relay', d: '0.2s' },
  { text: 'terrain grid · 96×96 · terrarium', d: '0.5s' },
  { text: 'glofas river discharge — synced', d: '0.8s' },
  { text: 'jev decision core — online', d: '1.05s' },
]

// Landing sequence: logo draws, boot log types in, progress fills, then the
// whole overlay dissolves (blur + fade + micro-scale) revealing the app.
export default function Boot({ onDone }: { onDone: () => void }) {
  const [exiting, setExiting] = useState(false)

  useEffect(() => {
    const t1 = setTimeout(() => setExiting(true), 1650)
    const t2 = setTimeout(onDone, 2250)
    return () => {
      clearTimeout(t1)
      clearTimeout(t2)
    }
  }, [onDone])

  return (
    <div className={`boot${exiting ? ' boot-exit' : ''}`} aria-hidden="true">
      <div className="boot-inner">
        <svg className="boot-logo" viewBox="0 0 64 64" fill="none">
          <path className="bl-1" d="M32 7C32 7 15 29 15 41a17 17 0 0 0 34 0C49 29 32 7 32 7Z" />
          <path className="bl-2" d="M23 42a9 9 0 0 0 18 0" />
        </svg>
        <div className="boot-word">AQUASENSE</div>
        <div className="boot-tag">Hydrological risk console</div>
        <div className="boot-lines">
          {BOOT_LINES.map((l) => (
            <span key={l.text} style={{ ['--d' as string]: l.d }}>{l.text}</span>
          ))}
        </div>
        <div className="boot-track">
          <div className="boot-bar" />
        </div>
      </div>
    </div>
  )
}
