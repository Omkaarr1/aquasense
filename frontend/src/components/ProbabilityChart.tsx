import {
  AreaChart, Area, XAxis, YAxis, Tooltip, ResponsiveContainer, ReferenceLine,
} from 'recharts'
import type { AnalysisResult } from '../lib/types'

export default function ProbabilityChart({ a }: { a: AnalysisResult }) {
  const data = a.timeline.map((t) => ({
    h: `${t.horizon_hours}h`,
    Probability: Math.round(t.probability * 1000) / 10,
    Depth: Math.round(t.max_depth * 100),
  }))

  return (
    <div className="card">
      <h3>Probability timeline</h3>
      <ResponsiveContainer width="100%" height={180}>
        <AreaChart data={data} margin={{ top: 4, right: 8, bottom: 0, left: -18 }}>
          <defs>
            <linearGradient id="probGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#2f8fff" stopOpacity={0.45} />
              <stop offset="100%" stopColor="#12b5a5" stopOpacity={0.04} />
            </linearGradient>
          </defs>
          <XAxis dataKey="h" tick={{ fontSize: 11, fill: '#5a7290' }} axisLine={false} tickLine={false} />
          <YAxis unit="%" tick={{ fontSize: 11, fill: '#5a7290' }} axisLine={false} tickLine={false} domain={[0, 100]} />
          <Tooltip
            contentStyle={{
              borderRadius: 12, border: '1px solid rgba(15,40,80,0.08)',
              boxShadow: '0 8px 32px rgba(20,50,90,0.12)', fontSize: 12.5,
            }}
            formatter={(v, name) => {
              const num = typeof v === 'number' ? v : Number(v)
              return name === 'Depth'
                ? [`${num} cm`, 'Max water depth']
                : [`${num}%`, 'Flood probability']
            }}
          />
          <ReferenceLine y={50} stroke="rgba(20,50,90,0.15)" strokeDasharray="4 4" />
          <Area
            type="monotone" dataKey="Probability" stroke="#2f8fff" strokeWidth={2.5}
            fill="url(#probGrad)" dot={{ r: 3.5, fill: '#2f8fff', strokeWidth: 0 }}
            activeDot={{ r: 5 }}
          />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  )
}
