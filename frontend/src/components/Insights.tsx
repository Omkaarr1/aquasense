import { useMemo } from 'react'
import type { AnalysisResult } from '../lib/types'
import { depthAt, fmtDepth, fmtFlow, fmtHour, sortMaps } from '../lib/risk'
import { depthSwatch } from '../lib/mapRender'
import { useTheme } from '../lib/theme'

function Panel({
  index, title, note, className = '', children,
}: {
  index: string
  title: string
  note?: React.ReactNode
  className?: string
  children: React.ReactNode
}) {
  return (
    <section className={`panel ${className}`}>
      <header className="panel-head">
        <span className="panel-index">{index}</span>
        <h3>{title}</h3>
        <span className="panel-rule" />
        {note && <span className="panel-note">{note}</span>}
      </header>
      {children}
    </section>
  )
}

export { Panel }

// ---- 01 · what is driving the risk -------------------------------------------

export function Drivers({ a }: { a: AnalysisResult }) {
  const factors = [...a.factors].sort((x, y) => y.weight - x.weight)
  return (
    <Panel index="01" title="What is driving it" note={factors.length ? `${factors.length} factors, strongest first` : undefined} className="span-5">
      {factors.length === 0 ? (
        <p className="quiet">No significant risk drivers right now — conditions are within safe limits.</p>
      ) : (
        <ol className="drivers">
          {factors.map((f) => {
            const pct = Math.round(Math.min(1, Math.max(0, f.weight)) * 100)
            return (
              <li key={f.name}>
                <div className="driver-top">
                  <b>{f.name}</b>
                  <span>{pct}</span>
                </div>
                <div className="meter" role="img" aria-label={`${f.name}: weight ${pct} of 100`}>
                  <i style={{ width: `${Math.max(2, pct)}%` }} />
                </div>
                <p>{f.detail}</p>
              </li>
            )
          })}
        </ol>
      )}
    </Panel>
  )
}

// ---- 02 · rain and ground ------------------------------------------------------

const TREND: Record<string, { glyph: string; label: string }> = {
  increasing: { glyph: '↗', label: 'Rain increasing' },
  decreasing: { glyph: '↘', label: 'Rain easing' },
  steady: { glyph: '→', label: 'Rain steady' },
}

function Tank({ value, label, sub }: { value: number; label: string; sub: string }) {
  const pct = Math.round(Math.min(1, Math.max(0, value)) * 100)
  return (
    <div className="tank">
      <div className="tank-glass" role="img" aria-label={`${label} ${pct} percent`}>
        <i style={{ height: `${pct}%` }} />
        <b>{pct}<small>%</small></b>
      </div>
      <div className="tank-text">
        <b>{label}</b>
        <span>{sub}</span>
      </div>
    </div>
  )
}

export function RainGround({ a }: { a: AnalysisResult }) {
  const w = a.weather
  const trend = TREND[w.trend] ?? { glyph: '·', label: w.trend }
  const observed = w.observed_rain_24h_mm ?? w.rain_24h_mm
  const soilSrc = w.soil_saturation_source.replace(/_/g, ' ')
  const builtSrc = (w.built_up_source ?? '').replace(/_/g, ' ')
  return (
    <Panel index="02" title="Rain & ground" note={`${trend.glyph} ${trend.label}`} className="span-4">
      <div className="stat-row">
        <div className="stat">
          <span>Fell · last 24 h</span>
          <b>{observed.toFixed(1)}<small>mm</small></b>
        </div>
        <div className="stat">
          <span>Forecast total</span>
          <b>{w.rain_forecast_total_mm.toFixed(1)}<small>mm</small></b>
        </div>
        <div className="stat">
          <span>Next 3 h</span>
          <b>{w.rain_next_3h_mm.toFixed(1)}<small>mm</small></b>
        </div>
        <div className="stat">
          <span>Peak intensity</span>
          <b>{w.rain_max_intensity_mm_h.toFixed(1)}<small>mm/h</small></b>
        </div>
      </div>
      <div className="tanks">
        <Tank value={w.soil_saturation} label="Soil saturation" sub={`How full the ground already is · ${soilSrc}`} />
        <Tank
          value={w.impervious_fraction ?? 0}
          label="Sealed surface"
          sub={`Ground that sheds rain instead of absorbing it${builtSrc ? ` · ${builtSrc}` : ''}`}
        />
      </div>
    </Panel>
  )
}

// ---- 03 · river ----------------------------------------------------------------

export function River({ a }: { a: AnalysisResult }) {
  const r = a.river
  if (!r.available) {
    return (
      <Panel index="03" title="River" className="span-3">
        <p className="quiet">No river discharge data for this location, so the outlook rests on rainfall and terrain alone.</p>
      </Panel>
    )
  }
  const util = r.capacity_utilization
  // Channel gauge: the bankfull reference sits at a fixed mark; the scale
  // stretches only when the forecast runs past it.
  const full = Math.max(1.4, util * 1.12)
  const mark = (1 / full) * 100
  const level = Math.min(100, (util / full) * 100)
  const over = util >= 1
  const tone = over ? 'var(--crit)' : util >= 0.8 ? 'var(--warn)' : 'var(--water)'
  const scale = r.scale ? r.scale.replace(/_/g, ' ') : 'river'
  return (
    <Panel index="03" title="River" note={scale} className="span-3">
      <div className="river">
        <div className="channel" role="img" aria-label={`Forecast peak discharge is ${Math.round(util * 100)} percent of the bankfull reference`}>
          <i className="channel-fill" style={{ height: `${level}%`, background: `linear-gradient(180deg, ${tone}, color-mix(in srgb, ${tone} 35%, transparent))` }} />
          <span className="channel-mark" style={{ bottom: `${mark}%` }}><em>bankfull ref.</em></span>
        </div>
        <div className="river-read">
          <b style={{ color: tone }}>{Math.round(util * 100)}<small>%</small></b>
          <span>of the 1-in-2-year reference level at forecast peak</span>
        </div>
      </div>
      <dl className="kv">
        <div><dt>Now</dt><dd>{fmtFlow(r.current_q_m3s)} m³/s</dd></div>
        <div><dt>Forecast peak</dt><dd>{fmtFlow(r.peak_forecast_q_m3s)} m³/s</dd></div>
        <div><dt>Days in spate · last 14</dt><dd>{r.spate_days}</dd></div>
        {r.return_period_years >= 1 && (
          <div><dt>Return period</dt><dd>~{r.return_period_years.toFixed(r.return_period_years < 10 ? 1 : 0)} yr</dd></div>
        )}
        <div><dt>Record</dt><dd>{r.hist_days} days · GloFAS</dd></div>
      </dl>
    </Panel>
  )
}

// ---- 04 · terrain cross-section -------------------------------------------------

const SEC_W = 1000
const SEC_H = 150

// West–east slice through the analysed point: the ground profile, with the
// water the model places on each cell at the scrubbed horizon drawn as a
// colour strip beneath it (true-scale water would be invisible at this
// vertical range).
export function TerrainSection({ a, hour }: { a: AnalysisResult; hour: number }) {
  const theme = useTheme()
  const t = a.terrain
  const n = t.grid.heights.length
  const mid = Math.floor(n / 2)
  const row = useMemo(() => t.grid.heights[mid] ?? [], [t.grid.heights, mid])
  const maps = useMemo(() => sortMaps(a.depth_maps), [a.depth_maps])
  const water = useMemo(() => depthAt(maps, hour)[mid] ?? [], [maps, hour, mid])

  const lo = Math.min(...row)
  const hi = Math.max(...row)
  const span = Math.max(1, hi - lo)
  const x = (c: number) => (c / Math.max(1, n - 1)) * SEC_W
  const y = (h: number) => 14 + (1 - (h - lo) / span) * (SEC_H - 28)
  const profile = row.map((h, c) => `${c ? 'L' : 'M'}${x(c).toFixed(1)} ${y(h).toFixed(1)}`).join(' ')
  const widthKm = (t.grid.cell_meters * n) / 1000
  const wettest = Math.max(0, ...water)
  const cellW = SEC_W / Math.max(1, n)

  return (
    <Panel
      index="04"
      title="Terrain section"
      note={`west → east through ${a.location.name} · ${widthKm.toFixed(1)} km`}
      className="span-12"
    >
      <div className="section">
        <div className="section-plot">
          <svg viewBox={`0 0 ${SEC_W} ${SEC_H}`} preserveAspectRatio="none" role="img" aria-label="Ground elevation profile along a west to east line through the location">
            <defs>
              <linearGradient id="sec-ground" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" style={{ stopColor: 'var(--section-fill-top)' }} />
                <stop offset="100%" style={{ stopColor: 'var(--section-fill-bottom)' }} />
              </linearGradient>
            </defs>
            {row.length > 1 && (
              <>
                <path d={`${profile} L${SEC_W} ${SEC_H} L0 ${SEC_H} Z`} fill="url(#sec-ground)" />
                <path d={profile} className="section-line" vectorEffect="non-scaling-stroke" />
              </>
            )}
            <line className="section-pin" x1={x(mid)} x2={x(mid)} y1="0" y2={SEC_H} vectorEffect="non-scaling-stroke" />
          </svg>
          <span className="section-elev section-elev-hi">{hi.toFixed(0)} m</span>
          <span className="section-elev section-elev-lo">{lo.toFixed(0)} m</span>
          <span className="section-here" style={{ left: `${(x(mid) / SEC_W) * 100}%` }}>{a.location.name}</span>
        </div>
        <div className="section-water" role="img" aria-label={`Modelled water along the section at ${fmtHour(hour)}, deepest ${fmtDepth(wettest)}`}>
          {water.map((d, c) => (
            <i key={c} style={{ left: `${(c * cellW * 100) / SEC_W}%`, width: `${(cellW * 100) / SEC_W + 0.05}%`, background: depthSwatch(d, theme) }} />
          ))}
        </div>
        <div className="section-cap">
          <span>W</span>
          <span>water along this line at {fmtHour(hour)}: {wettest >= 0.02 ? `up to ${fmtDepth(wettest)}` : 'none'}</span>
          <span>E</span>
        </div>
      </div>
      <dl className="kv kv-row">
        <div><dt>Relief in view</dt><dd>{(t.max_elev - t.min_elev).toFixed(0)} m</dd></div>
        <div><dt>Lowest · highest</dt><dd>{t.min_elev.toFixed(0)} m · {t.max_elev.toFixed(0)} m</dd></div>
        <div><dt>At {a.location.name}</dt><dd>{t.center_elev.toFixed(0)} m</dd></div>
        <div><dt>Mean slope</dt><dd>{(t.mean_slope * 100).toFixed(1)}%</dd></div>
        <div><dt>Ground in depressions</dt><dd>{Math.round(t.depression_fraction * 100)}%</dd></div>
      </dl>
    </Panel>
  )
}

// ---- 06 · data sources -----------------------------------------------------------

const SOURCE_ORIGIN: Record<string, string> = {
  terrain: 'AWS Terrain Tiles',
  rainfall_forecast: 'Open-Meteo',
  rainfall_history: 'Open-Meteo archive',
  river_discharge: 'GloFAS via Open-Meteo',
  ensemble_forecast: 'Open-Meteo ensemble',
  land_cover: 'Satellite imagery',
}

const STATUS_LABEL: Record<string, string> = {
  fresh: 'live',
  stale: 'stale',
  missing: 'missing',
  invalid: 'invalid',
}

export function DataSources({ a }: { a: AnalysisResult }) {
  const made = new Date(a.created_at)
  const stamp = Number.isNaN(made.getTime()) ? '' : `${made.toISOString().slice(0, 16).replace('T', ' ')} UTC`
  return (
    <Panel index="06" title="Data behind this" note={stamp ? `analysed ${stamp}` : undefined} className="span-5">
      <ul className="sources">
        {a.data_quality.map((d) => (
          <li key={d.name}>
            <i className={`status status-${d.status}`} />
            <div>
              <b>{d.name.replace(/_/g, ' ')}</b>
              <span>{[SOURCE_ORIGIN[d.name], d.detail].filter(Boolean).join(' · ')}</span>
            </div>
            <em className={`status-text status-${d.status}`}>{STATUS_LABEL[d.status] ?? d.status}</em>
          </li>
        ))}
      </ul>
    </Panel>
  )
}
