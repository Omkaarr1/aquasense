import { useEffect, useMemo, useRef, useState } from 'react'
import type { AnalysisResult } from '../lib/types'
import { clockAt, fmtArea, fmtDepth, fmtHour, fmtPct, hourRange, sampleTimeline } from '../lib/risk'

const H = 130
const M = { top: 22, right: 46, bottom: 22, left: 40 }
const FLOOD_CM = 15

interface Props {
  a: AnalysisResult
  hour: number
  playing: boolean
  onHour: (h: number) => void
  onPlaying: (p: boolean) => void
}

// The time dock: one scrubbable chart that drives the map, the probe and the
// terrain section. Cumulative probability (area), per-hour hazard (bars) and
// deepest modelled water (line, right axis) share a single cursor.
export default function Timeline({ a, hour, playing, onHour, onPlaying }: Props) {
  const wrapRef = useRef<HTMLDivElement | null>(null)
  const [w, setW] = useState(720)

  useEffect(() => {
    const el = wrapRef.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setW(Math.max(280, Math.round(e.contentRect.width))))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const tl = a.timeline
  const [lo, hi] = hourRange(tl)
  const plotW = w - M.left - M.right
  const plotH = H - M.top - M.bottom
  const x = (h: number) => M.left + ((h - lo) / (hi - lo || 1)) * plotW
  const yPct = (p: number) => M.top + (1 - p) * plotH
  const cmMax = useMemo(() => Math.max(20, Math.ceil((Math.max(0, ...tl.map((t) => t.max_depth)) * 120) / 10) * 10), [tl])
  const yCm = (cm: number) => M.top + (1 - cm / cmMax) * plotH

  const line = (get: (i: number) => number) => tl.map((t, i) => `${i ? 'L' : 'M'}${x(t.horizon_hours).toFixed(1)} ${get(i).toFixed(1)}`).join(' ')
  const probLine = line((i) => yPct(tl[i].probability))
  const probArea = tl.length ? `${probLine} L${x(hi).toFixed(1)} ${yPct(0)} L${x(lo).toFixed(1)} ${yPct(0)} Z` : ''
  const depthLine = line((i) => yCm(tl[i].max_depth * 100))
  const barW = Math.max(2, Math.min(6, (plotW / Math.max(1, tl.length)) * 0.22))

  const at = sampleTimeline(tl, hour)
  const snapshots = useMemo(() => a.depth_maps.map((d) => d.horizon_hours).sort((p, q) => p - q), [a.depth_maps])
  const ticks = useMemo(() => {
    const out: number[] = []
    const stepH = w < 520 ? 6 : 3
    for (let h = Math.ceil(lo / stepH) * stepH; h <= hi; h += stepH) out.push(h)
    if (out[0] !== lo) out.unshift(lo)
    return out
  }, [lo, hi, w])

  const hourFromClient = (clientX: number) => {
    const rect = wrapRef.current?.getBoundingClientRect()
    if (!rect) return hour
    const f = (clientX - rect.left - M.left) / (plotW || 1)
    // half-hour detents keep the readouts steady while dragging
    return Math.min(hi, Math.max(lo, Math.round((lo + f * (hi - lo)) * 2) / 2))
  }

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId)
    onPlaying(false)
    onHour(hourFromClient(e.clientX))
  }
  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.currentTarget.hasPointerCapture(e.pointerId)) onHour(hourFromClient(e.clientX))
  }
  const onKeyDown = (e: React.KeyboardEvent) => {
    const jump: Record<string, number> = {
      ArrowLeft: Math.ceil(hour) - 1,
      ArrowDown: Math.ceil(hour) - 1,
      ArrowRight: Math.floor(hour) + 1,
      ArrowUp: Math.floor(hour) + 1,
      Home: lo,
      End: hi,
    }
    if (!(e.key in jump)) return
    e.preventDefault()
    onPlaying(false)
    onHour(Math.min(hi, Math.max(lo, jump[e.key])))
  }

  const cx = x(hour)
  const flagLeft = Math.min(w - 46, Math.max(46, cx))

  return (
    <section className="dock" aria-label="Forecast timeline">
      <div className="dock-transport">
        <button
          className={`play${playing ? ' on' : ''}`}
          onClick={() => onPlaying(!playing)}
          aria-label={playing ? 'Pause the forecast animation' : 'Play the forecast animation'}
        >
          {playing ? (
            <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true"><rect x="3" y="2.5" width="3.6" height="11" rx="1" fill="currentColor" /><rect x="9.4" y="2.5" width="3.6" height="11" rx="1" fill="currentColor" /></svg>
          ) : (
            <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true"><path d="M4.5 2.6v10.8a.6.6 0 0 0 .92.5l8.3-5.4a.6.6 0 0 0 0-1L5.42 2.1a.6.6 0 0 0-.92.5Z" fill="currentColor" /></svg>
          )}
        </button>
        <div className="dock-now">
          <b>{fmtHour(hour).slice(0, -1)}<small>h</small></b>
          <span>{clockAt(a, hour)} local</span>
        </div>
      </div>

      <div
        ref={wrapRef}
        className="dock-chart"
        role="slider"
        tabIndex={0}
        aria-label="Forecast horizon"
        aria-valuemin={lo}
        aria-valuemax={hi}
        aria-valuenow={Math.round(hour * 10) / 10}
        aria-valuetext={`plus ${fmtHour(hour).slice(1, -1)} hours, flood probability ${fmtPct(at?.probability ?? 0)} percent`}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onKeyDown={onKeyDown}
      >
        <svg width={w} height={H} viewBox={`0 0 ${w} ${H}`} aria-hidden="true">
          <defs>
            <linearGradient id="tl-prob" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--water)" stopOpacity="0.34" />
              <stop offset="100%" stopColor="var(--water)" stopOpacity="0.02" />
            </linearGradient>
          </defs>

          {[0, 0.5, 1].map((p) => (
            <g key={p}>
              <line className="tl-grid" x1={M.left} x2={w - M.right} y1={yPct(p)} y2={yPct(p)} />
              <text className="tl-axis" x={M.left - 8} y={yPct(p) + 3} textAnchor="end">{p * 100}%</text>
            </g>
          ))}
          <text className="tl-axis tl-axis-depth" x={w - M.right + 11} y={yCm(cmMax) + 3}>{cmMax} cm</text>

          {/* 15 cm: the depth the model counts as flooding */}
          <line className="tl-threshold" x1={M.left} x2={w - M.right} y1={yCm(FLOOD_CM)} y2={yCm(FLOOD_CM)} />
          <text className="tl-axis tl-axis-depth" x={w - M.right + 11} y={yCm(FLOOD_CM) + 3}>{FLOOD_CM}</text>

          {tl.map((t) => {
            const hz = t.hazard_rate ?? 0
            const top = yPct(hz)
            return (
              <rect
                key={t.horizon_hours}
                className="tl-hazard"
                x={x(t.horizon_hours) - barW / 2}
                y={top}
                width={barW}
                height={Math.max(0, yPct(0) - top)}
                rx={Math.min(1.5, barW / 2)}
              />
            )
          })}
          <path d={probArea} fill="url(#tl-prob)" />
          <path className="tl-prob" d={probLine} />
          <path className="tl-depth" d={depthLine} />

          {ticks.map((h) => (
            <text key={h} className="tl-axis" x={x(h)} y={H - 6} textAnchor="middle">+{h}h</text>
          ))}
          {snapshots.map((h) => (
            <path key={h} className="tl-snap" d={`M${x(h)} ${yPct(0) - 3.5} l3.5 3.5 l-3.5 3.5 l-3.5 -3.5 Z`} />
          ))}

          <line className="tl-cursor" x1={cx} x2={cx} y1={M.top - 6} y2={yPct(0)} />
          {at && (
            <>
              <circle className="tl-dot tl-dot-depth" cx={cx} cy={yCm(at.max_depth * 100)} r="4" />
              <circle className="tl-dot" cx={cx} cy={yPct(at.probability)} r="4.5" />
            </>
          )}
        </svg>
        <span className="tl-flag" style={{ left: flagLeft }}>{fmtHour(hour)}</span>
      </div>

      <div className="dock-read">
        <div>
          <span><i className="dot dot-prob" />Flood by then</span>
          <b>{fmtPct(at?.probability ?? 0)}<small>%</small></b>
        </div>
        <div>
          <span><i className="dot dot-hazard" />Hazard this hour</span>
          <b>{fmtPct(at?.hazard_rate ?? 0)}<small>%</small></b>
        </div>
        <div>
          <span><i className="dot dot-depth" />Deepest water</span>
          <b>{fmtDepth(at?.max_depth ?? 0)}</b>
        </div>
        <div>
          <span><i className="dot dot-area" />Flooded area</span>
          <b>{fmtArea(at?.affected_area_km2 ?? 0)}</b>
        </div>
      </div>
    </section>
  )
}
