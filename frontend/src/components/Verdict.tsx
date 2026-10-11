import { useEffect, useRef, useState } from 'react'
import type { AnalysisResult } from '../lib/types'
import { fmtArea, fmtDepth, fmtHour, fmtPct, MECHANISM, MECHANISM_ORDER, peakOf, severityStyle } from '../lib/risk'

const CX = 110
const CY = 110
const R = 92
const SWEEP = 270 // degrees of dial, opening at the bottom
const R_FILL = 74

// Two periods wider than the dial, so the wave can drift a full period
// (110 units) without ever showing its end.
const wave = (amp: number) => `M-110 0 q27.5 ${amp} 55 0${' t55 0'.repeat(11)} V240 H-110 Z`

// Point on the dial: 0 -> lower left, 1 -> lower right, sweeping clockwise
// over the top.
function polar(r: number, f: number): [number, number] {
  const deg = -SWEEP / 2 + f * SWEEP
  const rad = (deg * Math.PI) / 180
  return [CX + r * Math.sin(rad), CY - r * Math.cos(rad)]
}

function arc(r: number, f0: number, f1: number): string {
  const [x0, y0] = polar(r, f0)
  const [x1, y1] = polar(r, f1)
  const large = (f1 - f0) * SWEEP > 180 ? 1 : 0
  return `M ${x0.toFixed(2)} ${y0.toFixed(2)} A ${r} ${r} 0 ${large} 1 ${x1.toFixed(2)} ${y1.toFixed(2)}`
}

// Eased 0 -> target sweep, so the dial fills as the verdict lands.
function useSweep(target: number): number {
  const [v, setV] = useState(0)
  const from = useRef(0)
  useEffect(() => {
    const dur = window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 1100
    const start = from.current
    const t0 = performance.now()
    let raf = 0
    const tick = (now: number) => {
      const t = dur === 0 ? 1 : Math.min(1, (now - t0) / dur)
      const cur = start + (target - start) * (1 - (1 - t) ** 3)
      from.current = cur
      setV(cur)
      if (t < 1) raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [target])
  return v
}

function Dial({ p, color }: { p: number; color: string }) {
  const v = useSweep(p)
  // Water level inside the dial rises with the probability.
  const level = CY + R_FILL - v * 2 * R_FILL
  const ticks = []
  for (let i = 0; i <= 20; i++) {
    const f = i / 20
    const major = i % 5 === 0
    const [x0, y0] = polar(major ? R - 16 : R - 13, f)
    const [x1, y1] = polar(R - 9, f)
    ticks.push(<line key={i} x1={x0} y1={y0} x2={x1} y2={y1} className={major ? 'dial-tick major' : 'dial-tick'} />)
  }
  return (
    <div className="dial">
      <svg viewBox="0 0 220 204" role="img" aria-label={`Flood probability ${fmtPct(p)} percent`}>
        <defs>
          <clipPath id="dial-clip"><circle cx={CX} cy={CY} r={R_FILL} /></clipPath>
        </defs>
        <circle cx={CX} cy={CY} r={R_FILL} className="dial-well" />
        <g clipPath="url(#dial-clip)">
          <g style={{ transform: `translateY(${level.toFixed(1)}px)` }}>
            <path className="dial-wave dial-wave-back" style={{ fill: color }} d={wave(-9)} />
            <path className="dial-wave" style={{ fill: color }} d={wave(7)} />
          </g>
        </g>
        <path d={arc(R, 0, 1)} className="dial-track" />
        {v > 0.002 && <path d={arc(R, 0, v)} className="dial-value" style={{ stroke: color }} />}
        {ticks}
        {[0, 50, 100].map((n) => {
          const [tx, ty] = polar(R + 13, n / 100)
          return <text key={n} x={tx} y={ty + 3} textAnchor="middle" className="dial-label">{n}</text>
        })}
      </svg>
      <div className="dial-read">
        <b>{fmtPct(p)}<small>%</small></b>
        <span>chance of flooding<br />in the next 24 h</span>
      </div>
    </div>
  )
}

export default function Verdict({ a }: { a: AnalysisResult }) {
  const sev = severityStyle(a.severity)
  const mech = MECHANISM[a.mechanism] ?? MECHANISM.none
  const peak = peakOf(a.timeline)
  const region = [a.location.admin1, a.location.country].filter((s) => s && s !== a.location.name).join(' · ')
  const lat = `${Math.abs(a.location.lat).toFixed(2)}°${a.location.lat >= 0 ? 'N' : 'S'}`
  const lon = `${Math.abs(a.location.lon).toFixed(2)}°${a.location.lon >= 0 ? 'E' : 'W'}`
  const mix = MECHANISM_ORDER.map((k) => ({ k, p: a.mechanism_probabilities?.[k] ?? 0 })).filter((m) => m.p >= 0.005)

  return (
    <section className="verdict" style={{ ['--sev' as string]: sev.color }}>
      <header className="verdict-head">
        <span className="eyebrow">Flood outlook</span>
        <h2>{a.location.name}</h2>
        <p>{[region, `${lat} ${lon}`].filter(Boolean).join(' · ')}</p>
      </header>

      <Dial p={a.final_probability} color={sev.color} />

      <div className="sev-pill">{sev.label}</div>

      <dl className="brief">
        <div>
          <dt>Mechanism</dt>
          <dd><b>{mech.label}</b><span>{mech.blurb}</span></dd>
        </div>
        <div>
          <dt>Onset</dt>
          <dd>
            {a.expected_onset_hours >= 0 ? (
              <><b>~{Math.round(a.expected_onset_hours)} h</b><span>until flooding is expected to begin</span></>
            ) : (
              <><b>—</b><span>no onset time resolved</span></>
            )}
          </dd>
        </div>
        <div>
          <dt>Peak water</dt>
          <dd>
            {peak.depth >= 0.02 ? (
              <><b>{fmtDepth(peak.depth)}</b><span>deepest modelled, at {fmtHour(peak.hour)}{peak.areaKm2 > 0 ? ` · ${fmtArea(peak.areaKm2)} flooded` : ''}</span></>
            ) : (
              <><b>none</b><span>no standing water modelled</span></>
            )}
          </dd>
        </div>
        <div>
          <dt>Confidence</dt>
          <dd>
            <b>{a.confidence}</b>
            <span>{a.ensemble?.available ? `${a.ensemble.members}-member rain ensemble` : 'single deterministic forecast'}</span>
          </dd>
        </div>
      </dl>

      {mix.length > 0 && (
        <div className="mech">
          <div className="mech-title">How it would flood</div>
          <div className="mech-bar" role="img" aria-label={mix.map((m) => `${MECHANISM[m.k].label} ${Math.round(m.p * 100)} percent`).join(', ')}>
            {mix.map((m) => (
              <i key={m.k} style={{ flexGrow: m.p, background: MECHANISM[m.k].color }} />
            ))}
          </div>
          <ul className="mech-keys">
            {mix.map((m) => (
              <li key={m.k}>
                <i style={{ background: MECHANISM[m.k].color }} />
                {MECHANISM[m.k].label}
                <b>{Math.round(m.p * 100)}%</b>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  )
}
