import type { AnalysisResult } from '../lib/types'

const SEV_COLORS: Record<string, string> = {
  none: '#8fbf9f',
  low: '#57b876',
  moderate: '#f5b942',
  high: '#f5822e',
  critical: '#e5484d',
}

export default function SummaryPanel({ a }: { a: AnalysisResult }) {
  const pct = Math.round(a.final_probability * 100)
  const color = SEV_COLORS[a.severity] ?? '#2f8fff'
  const onset = a.expected_onset_hours >= 0 ? `~${Math.round(a.expected_onset_hours)} h` : '—'
  const h3 = a.timeline.find((t) => t.horizon_hours === 3)
  const h24 = a.timeline.find((t) => t.horizon_hours === 24)

  return (
    <div className="card">
      <h3>Risk Assessment</h3>
      <div className="risk-hero">
        <div className="risk-ring" style={{ ['--p' as string]: pct, ['--ring-color' as string]: color }}>
          <div className="risk-ring-inner" style={{ color }}>{pct}%</div>
        </div>
        <div>
          <div style={{ fontWeight: 700, fontSize: 16 }}>{a.location.name}</div>
          <div style={{ fontSize: 12.5, color: 'var(--text-dim)', marginBottom: 6 }}>
            {[a.location.admin1, a.location.country].filter(Boolean).join(', ')}
          </div>
          <span className="severity-badge" style={{ background: `${color}22`, color }}>
            {a.severity} risk
          </span>
          <div style={{ fontSize: 12, color: 'var(--text-dim)', marginTop: 6 }}>
            Confidence: <b>{a.confidence}</b> · Mechanism: <b style={{ textTransform: 'capitalize' }}>{a.mechanism}</b>
          </div>
        </div>
      </div>
      <div className="hero-meta">
        <div><span>Expected onset</span><b>{onset}</b></div>
        <div><span>Max depth (3 h)</span><b>{h3 ? `${(h3.max_depth * 100).toFixed(0)} cm` : '—'}</b></div>
        <div><span>Affected area (3 h)</span><b>{h3 ? `${h3.affected_area_km2.toFixed(2)} km²` : '—'}</b></div>
        <div><span>Affected area (24 h)</span><b>{h24 ? `${h24.affected_area_km2.toFixed(2)} km²` : '—'}</b></div>
        <div><span>Rain (24 h)</span><b>{a.weather.rain_24h_mm.toFixed(1)} mm</b></div>
        <div><span>Soil saturation</span><b>{Math.round(a.weather.soil_saturation * 100)}%</b></div>
        <div><span>Rain trend</span><b style={{ textTransform: 'capitalize' }}>{a.weather.trend}</b></div>
        <div><span>River utilization</span><b>{a.river.available ? `${Math.round(a.river.capacity_utilization * 100)}%` : 'n/a'}</b></div>
      </div>
      {(h3?.max_depth ?? 0) < 0.01 && a.river.available && a.river.capacity_utilization > 1 && a.final_probability >= 0.3 && (
        <div style={{
          marginTop: 12, fontSize: 12, lineHeight: 1.5, color: 'var(--text-dim)',
          background: 'var(--accent-soft)', borderRadius: 10, padding: '8px 12px',
        }}>
          <b style={{ color: 'var(--text)' }}>River-driven risk:</b> the threat comes from the nearby river
          ({Math.round(a.river.capacity_utilization * 100)}% of its reference level{a.river.scale ? `, ${a.river.scale.replace('_', ' ')}` : ''}),
          not from local standing water — so grid-cell depth is not resolvable at this resolution.
        </div>
      )}
    </div>
  )
}
