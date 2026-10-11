import { useState } from 'react'
import type { AnalysisResult, JevAnswer, JevStage } from '../lib/types'
import { Panel } from './Insights'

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
  dominant_factor: 'Dominant factor',
}

const STAGE_HINTS: Record<string, string> = {
  'Situation assessment': 'What is driving the risk?',
  'Impact analysis': 'Impact deep-dive — Jev picks what to examine next',
  'Final synthesis': 'Reconciles all rounds into the final call',
  'Focused deep-dive': 'Follow-up on the factor Jev flagged as most uncertain',
  'Probability re-sample': 'Independent re-draw of the final probability',
}

// Loop-mode deep dives are named "Focused deep-dive: <focus>".
const stageHint = (name: string) => STAGE_HINTS[name.split(':')[0].replace(/ \d+\/\d+$/, '')] ?? ''

// Jev answers with snake_case option ids.
const pretty = (s: string) => s.replace(/_/g, ' ')

// Shown, dimmed, when the loop did not run: what it would have added.
const GHOST_STAGES = ['Situation assessment', 'Impact analysis', 'Final synthesis']

type Tab = 'chain' | 'json'

export default function JevPanel({ a }: { a: AnalysisResult }) {
  const [tab, setTab] = useState<Tab>('chain')
  const jev = a.jev
  const stages = jev.stages ?? []
  const [openStage, setOpenStage] = useState<number>(Math.max(0, stages.length - 1))

  return (
    <Panel
      index="05"
      title="Jev decision chain"
      className="span-7"
      note={
        <span className={`jev-status ${jev.available ? 'on' : 'off'}`}>
          {jev.available ? `typesafe/jev · ${stages.length} rounds` : 'not used for this run'}
        </span>
      }
    >
      {stages.length === 0 ? (
        <div className="jev-off">
          <b>This outlook comes straight from the physical model.</b>
          <p>
            {jev.error
              ? `The Jev decision loop could not be reached (${jev.error}), so nothing was re-weighed.`
              : 'The Jev decision loop was not run, so the probability, severity and mechanism above are the hydrology model\u2019s own.'}
          </p>
          <ol className="jev-ghost" aria-label="Rounds the decision loop runs when it is enabled">
            {GHOST_STAGES.map((name, i) => (
              <li key={name}>
                <span>{String(i + 1).padStart(2, '0')}</span>
                <b>{name}</b>
                <p>{STAGE_HINTS[name]}</p>
              </li>
            ))}
          </ol>
        </div>
      ) : (
        <>
          <div className="jev-tabs" role="tablist">
            <button role="tab" aria-selected={tab === 'chain'} className={tab === 'chain' ? 'active' : ''} onClick={() => setTab('chain')}>Decision chain</button>
            <button role="tab" aria-selected={tab === 'json'} className={tab === 'json' ? 'active' : ''} onClick={() => setTab('json')}>Raw JSON</button>
          </div>

          {tab === 'chain' && (
            <div className="jev-chain">
              <div className="stage-rail">
                {stages.map((s, i) => (
                  <button
                    key={`${s.name}-${i}`}
                    className={`stage-node${i === openStage ? ' open' : ''}${s.error ? ' failed' : ''}`}
                    aria-pressed={i === openStage}
                    onClick={() => setOpenStage(i)}
                  >
                    <span className="stage-dot">{s.error ? '!' : i + 1}</span>
                    <span>
                      <span className="stage-name">{pretty(s.name)}</span>
                      <span className="stage-hint">{stageHint(s.name)}</span>
                    </span>
                  </button>
                ))}
              </div>
              <div className="stage-detail">
                {stages[openStage] && <StageAnswers stage={stages[openStage]} />}
                {jev.usage && (
                  <div className="jev-usage">
                    {jev.usage.input_tokens ?? 0} in · {jev.usage.output_tokens ?? 0} out tokens across {stages.length} calls
                  </div>
                )}
              </div>
            </div>
          )}

          {tab === 'json' && (
            <div>
              {stages.map((s, i) => (
                <details key={`${s.name}-${i}`} className="jev-json-item">
                  <summary>{s.name} — request &amp; response</summary>
                  <pre className="jev-pre">{JSON.stringify({ request: s.request, response: s.response, error: s.error }, null, 2)}</pre>
                </details>
              ))}
            </div>
          )}
        </>
      )}
    </Panel>
  )
}

function StageAnswers({ stage }: { stage: JevStage }) {
  if (stage.error) {
    return <p className="jev-fallback failed">Stage failed: {stage.error}</p>
  }
  if (!stage.answers) return <p className="jev-fallback">No answers.</p>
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
        <b>
          {pretty(mainLabel)}
          {conf && <small> · conf {conf}</small>}
        </b>
      </div>
      <div className="prob-bar-track">
        <div
          className="prob-bar"
          style={{ width: `${Math.round((ans.type === 'choice' ? (ans.confidence ?? 0) : mainValue) * 100)}%` }}
        />
      </div>
      {probs.length > 0 && ans.type !== 'noul' && (
        <div className="answer-probs">
          {probs
            .sort((x, y) => y[1] - x[1])
            .map(([k, v]) => (
              <small key={k}>{pretty(k)} {Math.round(v * 100)}%</small>
            ))}
        </div>
      )}
    </div>
  )
}
