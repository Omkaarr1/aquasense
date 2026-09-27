import { useState } from 'react'
import SearchBox from './components/SearchBox'
import FloodMap from './components/FloodMap'
import SummaryPanel from './components/SummaryPanel'
import ProbabilityChart from './components/ProbabilityChart'
import FactorsPanel from './components/FactorsPanel'
import JevPanel from './components/JevPanel'
import DataQualityPanel from './components/DataQualityPanel'
import { analyze } from './lib/api'
import type { AnalysisResult, GeocodeResult } from './lib/types'

const STEPS = ['Fetching terrain', 'Loading weather & river data', 'Running hydrology model', 'Asking Jev']

export default function App() {
  const [result, setResult] = useState<AnalysisResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [step, setStep] = useState(0)
  const [error, setError] = useState('')

  const run = async (loc: GeocodeResult) => {
    setLoading(true)
    setError('')
    setResult(null)
    setStep(0)
    const stepper = setInterval(() => setStep((s) => Math.min(s + 1, STEPS.length - 1)), 900)
    try {
      const res = await analyze({
        lat: loc.latitude,
        lon: loc.longitude,
        name: loc.name,
        country: loc.country,
        admin1: loc.admin1,
        population: loc.population,
      })
      setResult(res)
      setStep(STEPS.length)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      clearInterval(stepper)
      setLoading(false)
    }
  }

  return (
    <div className="app">
      <header className="app-header">
        <div className="brand">
          <div className="brand-icon">◍</div>
          <h1>
            AquaSense
            <span>Real-time flood prediction & risk assessment</span>
          </h1>
        </div>
        <div style={{ width: 380 }}>
          <SearchBox onSelect={run} />
        </div>
      </header>

      {error && <div className="error-banner">{error}</div>}

      {!result && !loading && <EmptyState />}

      {loading && <LoadingState step={step} />}

      {result && (
        <div className="results-col">
          <FloodMap a={result} />
          <SummaryPanel a={result} />
          <FactorsPanel a={result} />
          <JevPanel a={result} />
          <DataQualityPanel a={result} />
          <ProbabilityChart a={result} />
        </div>
      )}

      <div className="footer-note">
        Probabilities are model estimates driven by a typesafe/jev decision model — not official warnings.
      </div>
    </div>
  )
}

function EmptyState() {
  return (
    <div className="empty-state">
      <div>
        <div style={{ fontSize: 52 }}>🌊</div>
        <h2>Search any place to assess flood risk</h2>
        <p>
          AquaSense fuses live rainfall forecasts, terrain elevation, soil saturation and GloFAS
          river discharge into a physical hydrology model, then an iterative <b>typesafe/jev</b> decision
          loop interrogates the evidence to produce a calibrated, explainable flood probability.
        </p>
      </div>
    </div>
  )
}

function LoadingState({ step }: { step: number }) {
  return (
    <div className="empty-state">
      <div>
        <div style={{ fontSize: 44 }}>🛰️</div>
        <h2>Analyzing location…</h2>
        <div className="stepper" style={{ textAlign: 'left', display: 'inline-flex' }}>
          {STEPS.map((s, i) => (
            <div key={s} className={`step ${i < step ? 'done' : i === step ? 'active' : ''}`}>
              {i < step ? <span className="step-check">✓</span>
                : i === step ? <span className="step-spinner" />
                : <span style={{ width: 14 }} />}
              {s}
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
