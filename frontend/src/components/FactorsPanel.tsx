import type { AnalysisResult } from '../lib/types'

export default function FactorsPanel({ a }: { a: AnalysisResult }) {
  const factors = a.factors
  return (
    <div className="panel">
      <div className="panel-head">
        <span className="panel-index">04</span>
        <h3>Contributing factors</h3>
        <span className="panel-rule" />
      </div>
      {factors.length === 0 ? (
        <p className="factor-empty">
          No significant risk drivers right now — conditions are within safe limits.
        </p>
      ) : (
        factors.map((f, i) => (
          <div className="factor" key={f.name}>
            <span className="factor-rank">{String(i + 1).padStart(2, '0')}</span>
            <div className="factor-body">
              <div className="factor-name">{f.name}</div>
              <div className="factor-detail">{f.detail}</div>
            </div>
            <div
              className="factor-track"
              title={`weight ${(f.weight * 100).toFixed(0)}%`}
              aria-label={`${f.name}, weight ${(f.weight * 100).toFixed(0)} percent`}
            >
              <div className="factor-bar" style={{ width: `${Math.max(6, Math.min(100, f.weight * 100))}%` }} />
            </div>
          </div>
        ))
      )}
    </div>
  )
}
