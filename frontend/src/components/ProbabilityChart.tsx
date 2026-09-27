import {
  ComposedChart, Area, Bar, Line, XAxis, YAxis, Tooltip, ResponsiveContainer,
  ReferenceLine, Legend, CartesianGrid,
} from 'recharts'
import type { AnalysisResult } from '../lib/types'

export default function ProbabilityChart({ a }: { a: AnalysisResult }) {
  const data = a.timeline.map((t) => ({
    h: `${t.horizon_hours}h`,
    Probability: Math.round(t.probability * 1000) / 10,
    Hazard: Math.round((t.hazard_rate ?? 0) * 1000) / 10,
    Depth: Math.round(t.max_depth * 100),
  }))

  return (
    <div className="card">
      <h3>
        Probability timeline
        {a.ensemble?.available && (
          <span style={{ fontSize: 11, fontWeight: 400, color: '#5a7290', marginLeft: 8 }}>
            ensemble: {a.ensemble.members} members ({a.ensemble.source})
          </span>
        )}
      </h3>
      <ResponsiveContainer width="100%" height={200}>
        <ComposedChart data={data} margin={{ top: 4, right: 4, bottom: 0, left: -18 }}>
          <defs>
            <linearGradient id="probGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#2f8fff" stopOpacity={0.45} />
              <stop offset="100%" stopColor="#12b5a5" stopOpacity={0.04} />
            </linearGradient>
          </defs>
          <CartesianGrid strokeDasharray="3 3" stroke="rgba(20,50,90,0.06)" />
          <XAxis
            dataKey="h" interval={3}
            tick={{ fontSize: 11, fill: '#5a7290' }} axisLine={false} tickLine={false}
          />
          <YAxis
            yAxisId="pct" unit="%" domain={[0, 100]}
            tick={{ fontSize: 11, fill: '#5a7290' }} axisLine={false} tickLine={false}
          />
          <YAxis
            yAxisId="cm" orientation="right" domain={[0, (max: number) => Math.max(20, max * 1.2)]}
            tick={{ fontSize: 11, fill: '#8a6d3b' }} axisLine={false} tickLine={false} width={30}
          />
          <Tooltip
            contentStyle={{
              borderRadius: 12, border: '1px solid rgba(15,40,80,0.08)',
              boxShadow: '0 8px 32px rgba(20,50,90,0.12)', fontSize: 12.5,
            }}
            formatter={(v, name) => {
              const num = typeof v === 'number' ? v : Number(v)
              if (name === 'Max water depth') return [`${num} cm`, name]
              return [`${num}%`, name === 'Probability' ? 'Flood probability (cumulative)' : 'Hazard this hour']
            }}
          />
          <Legend wrapperStyle={{ fontSize: 11.5 }} />
          <ReferenceLine yAxisId="pct" y={50} stroke="rgba(20,50,90,0.15)" strokeDasharray="4 4" />
          <Bar
            yAxisId="pct" dataKey="Hazard" name="Hazard this hour" fill="#12b5a5"
            fillOpacity={0.55} barSize={6} radius={[2, 2, 0, 0]}
          />
          <Area
            yAxisId="pct" type="monotone" dataKey="Probability" name="Probability"
            stroke="#2f8fff" strokeWidth={2.5} fill="url(#probGrad)"
            dot={false} activeDot={{ r: 5 }}
          />
          <Line
            yAxisId="cm" type="monotone" dataKey="Depth" name="Max water depth"
            stroke="#c98a2d" strokeWidth={2} dot={false} activeDot={{ r: 4 }}
          />
        </ComposedChart>
      </ResponsiveContainer>
    </div>
  )
}
