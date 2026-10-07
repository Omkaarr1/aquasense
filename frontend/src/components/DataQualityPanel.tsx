import type { AnalysisResult } from '../lib/types'

export default function DataQualityPanel({ a }: { a: AnalysisResult }) {
  return (
    <div className="panel">
      <div className="panel-head">
        <span className="panel-index">06</span>
        <h3>Data sources</h3>
        <span className="panel-rule" />
      </div>
      <div className="dq-chips">
        {a.data_quality.map((d) => (
          <span className="dq-chip" key={d.name} title={d.detail}>
            <span className={`dq-dot ${d.status}`} />
            {d.name.replace(/_/g, ' ')}
          </span>
        ))}
      </div>
      <div className="dq-note">
        terrain: aws terrain tiles · weather & soil: open-meteo · river: glofas
        (open-meteo flood api) · decision model: typesafe/jev
      </div>
    </div>
  )
}
