import type { AnalysisResult } from '../lib/types'

export default function DataQualityPanel({ a }: { a: AnalysisResult }) {
  return (
    <div className="card">
      <h3>Data sources</h3>
      <div>
        {a.data_quality.map((d) => (
          <span className="dq-chip" key={d.name} title={d.detail}>
            <span className={`dq-dot ${d.status}`} />
            {d.name.replace(/_/g, ' ')}
          </span>
        ))}
      </div>
      <div style={{ fontSize: 11.5, color: 'var(--text-dim)', marginTop: 8, lineHeight: 1.6 }}>
        Terrain: AWS Terrain Tiles · Weather &amp; soil: Open-Meteo · River discharge: GloFAS
        (via Open-Meteo Flood API) · Decision model: typesafe/jev via Command Code Provider API
      </div>
    </div>
  )
}
