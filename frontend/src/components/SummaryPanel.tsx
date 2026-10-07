import { useEffect, useState } from 'react'
import type { AnalysisResult } from '../lib/types'

const SEV_COLORS: Record<string, string> = {
  none: '#3d8f74',
  low: '#2f9e6e',
  moderate: '#d9a514',
  high: '#e8762e',
  critical: '#d64550',
}

const ZONES: [number, number, string][] = [
  [0, 0.3, '#2f9e6e'],
  [0.3, 0.6, '#d9a514'],
  [0.6, 0.85, '#e8762e'],
  [0.85, 1, '#d64550'],
]

const CX = 110
const CY = 112
const R = 86

function polar(r: number, deg: number): [number, number] {
  const rad = (deg * Math.PI) / 180
  return [CX + r * Math.cos(rad), CY - r * Math.sin(rad)]
}

function arcPath(r: number, a0: number, a1: number): string {
  const [x0, y0] = polar(r, a0)
  const [x1, y1] = polar(r, a1)
  return `M ${x0.toFixed(2)} ${y0.toFixed(2)} A ${r} ${r} 0 0 1 ${x1.toFixed(2)} ${y1.toFixed(2)}`
}

const p2a = (p: number) => -90 + p * 180

function Gauge({ pct, color }: { pct: number; color: string }) {
  const [angle, setAngle] = useState(-90)

  useEffect(() => {
    const raf = requestAnimationFrame(() => setAngle(p2a(pct)))
    return () => cancelAnimationFrame(raf)
  }, [pct])

  const ticks = []
  for (let p = 0; p <= 100; p += 5) {
    const a = p2a(p)
    const major = p % 25 === 0
    const [x0, y0] = polar(major ? 73 : 76, a)
    const [x1, y1] = polar(81, a)
    ticks.push(
      <line
        key={p}
        x1={x0} y1={y0} x2={x1} y2={y1}
        className={major ? 'gauge-tick-major' : 'gauge-tick'}
      />,
    )
  }

  return (
    <svg viewBox="0 0 220 158" role="img" aria-label={`Flood probability ${pct} percent`}>
      <path d={arcPath(R, -90, 90)} className="gauge-track" stroke-width="7" fill="none" stroke-linecap="round" />
      {ZONES.map(([from, to, c]) => (
        <path key={c} d={arcPath(R, p2a(from), p2a(to))} className="gauge-zone" stroke={c} stroke-width="7" fill="none" />
      ))}
      {pct > 0 && (
        <path
          d={arcPath(R, -90, Math.max(-90 + 0.01, p2a(pct)))}
          className="gauge-value-arc"
          stroke={color}
          stroke-width="7"
          fill="none"
          stroke-linecap="round"
        />
      )}
      {ticks}
      {[0, 25, 50, 75, 100].map((p) => {
        const [x, y] = polar(96, p2a(p))
        return (
          <text key={p} x={x} y={y + 3} textAnchor="middle" className="gauge-label">{p}</text>
        )
      })}
      <g
        className="gauge-needle"
        style={{ transform: `rotate(${angle}deg)`, transformOrigin: `${CX}px ${CY}px`, transformBox: 'view-box' }}
      >
        <line x1={CX} y1={CY} x2={CX} y2={CY - 66} stroke="var(--ink)" stroke-width="2.6" stroke-linecap="round" />
      </g>
      <circle cx={CX} cy={CY} r="5" fill="var(--ink)" />
    </svg>
  )
}

export default function SummaryPanel({ a }: { a: AnalysisResult }) {
  const pct = Math.round(a.final_probability * 100)
  const color = SEV_COLORS[a.severity] ?? '#0e7490'
  const sevLabel = a.severity === 'none' ? 'no active risk' : `${a.severity} risk`
  const onset = a.expected_onset_hours >= 0 ? `~${Math.round(a.expected_onset_hours)} h` : '—'
  const h3 = a.timeline.find((t) => t.horizon_hours === 3)
  const h24 = a.timeline.find((t) => t.horizon_hours === 24)

  return (
    <div className="panel">
      <div className="panel-head">
        <span className="panel-index">01</span>
        <h3>Risk assessment</h3>
        <span className="panel-rule" />
        <span className="panel-note">
          {a.location.lat.toFixed(2)}° · {a.location.lon.toFixed(2)}°
        </span>
      </div>

      <div className="verdict-row">
        <div className="gauge-wrap">
          <Gauge pct={pct} color={color} />
          <div className="gauge-readout">
            <div className="gauge-num" style={{ color }}>
              {pct}<small>%</small>
            </div>
            <div className="gauge-sev">flood probability</div>
          </div>
        </div>
        <div className="verdict-info">
          <div className="verdict-place">{a.location.name}</div>
          <div className="verdict-region">
            {[a.location.admin1, a.location.country].filter(Boolean).join(' · ')}
          </div>
          <span className="severity-badge" style={{ color, background: `${color}14` }}>
            {sevLabel}
          </span>
          <div className="verdict-line">
            Confidence <b>{a.confidence}</b> · Mechanism{' '}
            <b style={{ textTransform: 'capitalize' }}>{a.mechanism}</b>
          </div>
        </div>
      </div>

      <div className="meta-grid">
        <div><span>Expected onset</span><b>{onset}</b></div>
        <div><span>Max depth · 3 h</span><b>{h3 ? `${(h3.max_depth * 100).toFixed(0)} cm` : '—'}</b></div>
        <div><span>Affected area · 3 h</span><b>{h3 ? `${h3.affected_area_km2.toFixed(2)} km²` : '—'}</b></div>
        <div><span>Affected area · 24 h</span><b>{h24 ? `${h24.affected_area_km2.toFixed(2)} km²` : '—'}</b></div>
        <div><span>Rain · 24 h</span><b>{a.weather.rain_24h_mm.toFixed(1)} mm</b></div>
        <div><span>Soil saturation</span><b>{Math.round(a.weather.soil_saturation * 100)}%</b></div>
        <div><span>Rain trend</span><b style={{ textTransform: 'capitalize' }}>{a.weather.trend}</b></div>
        <div><span>River utilization</span><b>{a.river.available ? `${Math.round(a.river.capacity_utilization * 100)}%` : 'n/a'}</b></div>
      </div>

      {a.river.available && a.river.capacity_utilization > 1 && a.final_probability >= 0.3 && (
        <div className="river-note">
          <b>River-driven risk:</b> the nearby river is at{' '}
          {Math.round(a.river.capacity_utilization * 100)}% of its reference level
          {a.river.scale ? ` (${a.river.scale.replace('_', ' ')})` : ''} — the surge is
          modelled as floodwater filling the low-lying depressions on the map.
        </div>
      )}
    </div>
  )
}
