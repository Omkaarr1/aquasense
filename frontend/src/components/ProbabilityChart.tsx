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

  const mono = "'IBM Plex Mono', Consolas, monospace"

  return (
    <div className="panel">
      <div className="panel-head">
        <span className="panel-index">03</span>
        <h3>Probability timeline</h3>
        <span className="panel-rule" />
        {a.ensemble?.available ? (
          <span className="chart-note">ensemble · {a.ensemble.members} members · {a.ensemble.source}</span>
        ) : (
          <span className="chart-note">24 h horizon</span>
        )}
      </div>
      <ResponsiveContainer width="100%" height={210}>
        <ComposedChart data={data} margin={{ top: 4, right: 4, bottom: 0, left: -18 }}>
          <defs>
            <linearGradient id="probGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#0e7490" stopOpacity={0.38} />
              <stop offset="100%" stopColor="#0e7490" stopOpacity={0.03} />
            </linearGradient>
          </defs>
          <CartesianGrid strokeDasharray="3 4" stroke="rgba(16,36,46,0.07)" />
          <XAxis
            dataKey="h" interval={3}
            tick={{ fontSize: 10, fill: '#5a7180', fontFamily: mono }} axisLine={false} tickLine={false}
          />
          <YAxis
            yAxisId="pct" unit="%" domain={[0, 100]}
            tick={{ fontSize: 10, fill: '#5a7180', fontFamily: mono }} axisLine={false} tickLine={false}
          />
          <YAxis
            yAxisId="cm" orientation="right" domain={[0, (max: number) => Math.max(20, max * 1.2)]}
            tick={{ fontSize: 10, fill: '#a0792f', fontFamily: mono }} axisLine={false} tickLine={false} width={34}
          />
          <Tooltip
            contentStyle={{
              borderRadius: 11,
              border: '1px solid rgba(16,36,46,0.13)',
              boxShadow: '0 10px 32px rgba(16,36,46,0.12)',
              fontSize: 12,
              fontFamily: mono,
              background: '#ffffff',
            }}
            labelStyle={{ color: '#10242e', fontWeight: 600 }}
            formatter={(v, name) => {
              const num = typeof v === 'number' ? v : Number(v)
              if (name === 'Max water depth') return [`${num} cm`, name]
              return [`${num}%`, name === 'Probability' ? 'Flood probability (cumulative)' : 'Hazard this hour']
            }}
          />
          <Legend wrapperStyle={{ fontSize: 11, fontFamily: mono, color: '#5a7180' }} />
          <ReferenceLine yAxisId="pct" y={50} stroke="rgba(16,36,46,0.18)" strokeDasharray="4 4" />
          <Bar
            yAxisId="pct" dataKey="Hazard" name="Hazard this hour" fill="#3aa6b8"
            fillOpacity={0.6} barSize={6} radius={[2, 2, 0, 0]}
          />
          <Area
            yAxisId="pct" type="monotone" dataKey="Probability" name="Probability"
            stroke="#0e7490" strokeWidth={2.5} fill="url(#probGrad)"
            dot={false} activeDot={{ r: 5, fill: '#0e7490' }}
          />
          <Line
            yAxisId="cm" type="monotone" dataKey="Depth" name="Max water depth"
            stroke="#c98a2d" strokeWidth={2} dot={false} activeDot={{ r: 4, fill: '#c98a2d' }}
          />
        </ComposedChart>
      </ResponsiveContainer>
    </div>
  )
}
