import type { AnalysisResult } from '../lib/types'

export default function FactorsPanel({ a }: { a: AnalysisResult }) {
  const factors = a.factors
  if (factors.length === 0) {
    return (
      <div className="card">
        <h3>Contributing factors</h3>
        <p style={{ fontSize: 13, color: 'var(--text-dim)', margin: 0 }}>
          No significant risk drivers right now — conditions are within safe limits.
        </p>
      </div>
    )
  }
  return (
    <div className="card">
      <h3>Contributing factors</h3>
      {factors.map((f) => (
        <div className="factor" key={f.name}>
          <div className="factor-bar" style={{ width: `${Math.max(8, f.weight * 56)}px` }} />
          <div>
            <div className="factor-name">{f.name}</div>
            <div className="factor-detail">{f.detail}</div>
          </div>
        </div>
      ))}
    </div>
  )
}
