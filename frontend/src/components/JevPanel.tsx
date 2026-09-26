import { useState } from 'react'
import type { AnalysisResult, JevAnswer, JevStage } from '../lib/types'

const LABELS: Record<string, string> = {
  flood_likely: 'Flood likely?',
  severity: 'Severity',
  mechanism: 'Mechanism',
  alert_urgency: 'Alert urgency',
  confidence: 'Confidence',
  rain_threat: 'Rain threat',
  river_threat: 'River threat',
  terrain_vulnerability: 'Terrain vulnerability',
  dominant_situation: 'Dominant driver',
  inundation_likelihood: 'Inundation likelihood',
  timing: 'Timing',
  exposure: 'Exposure',
  recommended_action: 'Recommended action',
  examine_next: 'Examine next',
  runoff_exceeds_drainage: 'Runoff exceeds drainage',
  intensity_spike_threat: 'Intensity spike threat',
  bank_overflow_likely: 'Bank overflow likely',
  inundation_connectivity: 'Floodplain connectivity',
  terrain_trap_likely: 'Terrain traps water',
  drainage_sufficient: 'Drainage sufficient',
  onset_within_6h: 'Onset within 6h',
  onset_within_24h: 'Onset within 24h',
}

const STAGE_HINTS: Record<string, string> = {
  'Situation assessment': 'What is driving the risk?',
  'Impact analysis': 'Impact deep-dive — JEV picks what to examine next',
  'Final synthesis': 'Reconciles all rounds into the final call',
  'Focused deep-dive': 'Follow-up on the factor JEV flagged as most uncertain',
}

type Tab = 'chain' | 'json'

export default function JevPanel({ a }: { a: AnalysisResult }) {
  const [tab, setTab] = useState<Tab>('chain')
  const [openStage, setOpenStage] = useState<number>(a.jev.stages ? a.jev.stages.length - 1 : 0)
  const jev = a.jev

  return (
    <div className="card">
      <h3>
        Jev decision chain{' '}
        <span style={{
          textTransform: 'none', fontWeight: 600, fontSize: 11,
          color: jev.available ? 'var(--teal)' : '#e5484d',
        }}>
          {jev.available ? `● typesafe/jev × ${jev.stages?.length ?? 0} calls` : '● fallback (physical model only)'}
        </span>
      </h3>

      <div className="jev-tabs">
        <button className={tab === 'chain' ? 'active' : ''} onClick={() => setTab('chain')}>Decision chain</button>
        <button className={tab === 'json' ? 'active' : ''} onClick={() => setTab('json')}>Raw JSON</button>
      </div>

      {tab === 'chain' && (
        <div>
          {jev.stages && jev.stages.length > 0 ? (
            <>
              <div className="stage-rail">
                {jev.stages.map((s, i) => (
                  <div key={s.name} className={`stage-node${i === openStage ? ' open' : ''}${s.error ? ' failed' : ''}`}
                    onClick={() => setOpenStage(i)}>
                    <div className="stage-dot">{s.error ? '!' : i + 1}</div>
                    <div>
                      <div className="stage-name">{s.name}</div>
                      <div className="stage-hint">{STAGE_HINTS[s.name] ?? ''}</div>
                    </div>
                  </div>
                ))}
              </div>

              {jev.stages[openStage] && (
                <div className="stage-detail">
                  <StageAnswers stage={jev.stages[openStage]} />
                </div>
              )}

              {jev.usage && (
                <div style={{ fontSize: 11.5, color: 'var(--text-dim)', marginTop: 8 }}>
                  Chain total — input {jev.usage.input_tokens ?? 0}, output {jev.usage.output_tokens ?? 0} tokens
                  across {jev.stages.length} calls
                </div>
              )}
            </>
          ) : (
            <p style={{ fontSize: 13, color: 'var(--text-dim)', margin: 0 }}>
              {jev.error ? `Jev unavailable: ${jev.error}` : 'No answers.'}
            </p>
          )}
        </div>
      )}

      {tab === 'json' && (
        <div className="jev-json-list">
          {(jev.stages ?? []).map((s) => (
            <details key={s.name} className="jev-json-item">
              <summary>{s.name} — request & response</summary>
              <pre className="jev-pre">{JSON.stringify({ request: s.request, response: s.response, error: s.error }, null, 2)}</pre>
            </details>
          ))}
          {(!jev.stages || jev.stages.length === 0) && (
            <pre className="jev-pre">{JSON.stringify({ note: 'Jev not called', error: jev.error }, null, 2)}</pre>
          )}
        </div>
      )}
    </div>
  )
}

function StageAnswers({ stage }: { stage: JevStage }) {
  if (stage.error) {
    return <p style={{ fontSize: 13, color: '#b23a3a' }}>Stage failed: {stage.error}</p>
  }
  if (!stage.answers) return <p style={{ fontSize: 13, color: 'var(--text-dim)' }}>No answers.</p>
  return (
    <div>
      {Object.entries(stage.answers).map(([k, ans]) => (
        <AnswerRow key={k} name={LABELS[k] ?? k} ans={ans} />
      ))}
    </div>
  )
}

function AnswerRow({ name, ans }: { name: string; ans: JevAnswer }) {
  let mainLabel = ''
  let mainValue = 0
  let probs: [string, number][] = []

  if (ans.type === 'noul') {
    mainLabel = ans.noul !== undefined ? `${Math.round(ans.noul * 100)}%` : '—'
    mainValue = ans.noul ?? 0
    probs = [['yes', ans.noul ?? 0], ['no', 1 - (ans.noul ?? 0)]]
  } else if (ans.type === 'choice') {
    mainLabel = ans.choice ?? '—'
    probs = Object.entries(ans.probabilities ?? {})
  } else if (ans.type === 'score') {
    mainLabel = ans.legend?.[String(Math.round(ans.score ?? 0))] ?? (ans.score ?? 0).toFixed(2)
    mainValue = Math.min(1, (ans.score ?? 0) / Math.max(1, Object.keys(ans.legend ?? {}).length - 1))
    probs = Object.entries(ans.probabilities ?? {}).map(([k, v]) => [ans.legend?.[k] ?? k, v] as [string, number])
  }

  const conf = ans.confidence !== undefined ? `${Math.round(ans.confidence * 100)}%` : undefined

  return (
    <div className="answer-row">
      <div className="answer-head">
        <span>{name}</span>
        <b style={{ textTransform: 'capitalize' }}>
          {mainLabel}
          {conf && <small style={{ color: 'var(--text-dim)', fontWeight: 500 }}> · conf {conf}</small>}
        </b>
      </div>
      <div className="prob-bar-track">
        <div
          className="prob-bar"
          style={{ width: `${Math.round((ans.type === 'choice' ? (ans.confidence ?? 0) : mainValue) * 100)}%` }}
        />
      </div>
      {probs.length > 0 && ans.type !== 'noul' && (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: '2px 10px', marginTop: 5 }}>
          {probs
            .sort((x, y) => y[1] - x[1])
            .map(([k, v]) => (
              <small key={k} style={{ fontSize: 11, color: 'var(--text-dim)', textTransform: 'capitalize' }}>
                {k} {Math.round(v * 100)}%
              </small>
            ))}
        </div>
      )}
    </div>
  )
}
