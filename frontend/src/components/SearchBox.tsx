import { useEffect, useMemo, useRef, useState } from 'react'
import { geocode } from '../lib/api'
import type { GeocodeResult } from '../lib/types'

interface Props {
  onSelect: (loc: GeocodeResult) => void
  autoFocus?: boolean
}

export default function SearchBox({ onSelect, autoFocus = false }: Props) {
  const [q, setQ] = useState('')
  const [results, setResults] = useState<GeocodeResult[]>([])
  const [open, setOpen] = useState(false)
  const [highlight, setHighlight] = useState(0)
  const abortRef = useRef<AbortController | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const justSelected = useRef(false)

  useEffect(() => {
    if (autoFocus && window.matchMedia('(pointer: fine)').matches) inputRef.current?.focus()
  }, [autoFocus])

  const onChange = (value: string) => {
    setQ(value)
    if (value.trim().length < 2) {
      abortRef.current?.abort()
      setResults([])
      setOpen(false)
    }
  }

  useEffect(() => {
    // After picking a result the input text changes, which would re-trigger
    // the search and re-open the dropdown — swallow that one pass.
    if (justSelected.current) {
      justSelected.current = false
      return
    }
    if (q.trim().length < 2) return
    const t = setTimeout(async () => {
      abortRef.current?.abort()
      const ctl = new AbortController()
      abortRef.current = ctl
      try {
        const res = await geocode(q, ctl.signal)
        if (ctl.signal.aborted) return
        setResults(res)
        setHighlight(0)
        setOpen(res.length > 0)
      } catch {
        /* ignore aborted lookups */
      }
    }, 220)
    return () => clearTimeout(t)
  }, [q])

  // Inline completion: the highlighted result that extends what was typed.
  const completion = useMemo(() => {
    if (!open || results.length === 0) return null
    const top = results[highlight] ?? results[0]
    if (top && top.name.toLowerCase().startsWith(q.toLowerCase()) && top.name.length > q.length) {
      return { from: top, rest: top.name.slice(q.length) }
    }
    return null
  }, [open, results, highlight, q])

  const pick = (r: GeocodeResult) => {
    justSelected.current = true
    abortRef.current?.abort()
    setOpen(false)
    setResults([])
    setQ(r.name)
    onSelect(r)
    inputRef.current?.blur()
  }

  const acceptCompletion = () => {
    if (completion) {
      setQ(completion.from.name)
    }
  }

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (!open && e.key !== 'Escape') return
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault()
        setHighlight((h) => Math.min(h + 1, results.length - 1))
        break
      case 'ArrowUp':
        e.preventDefault()
        setHighlight((h) => Math.max(h - 1, 0))
        break
      case 'Tab':
        if (completion) {
          e.preventDefault()
          acceptCompletion()
        }
        break
      case 'Enter': {
        e.preventDefault()
        if (completion && results[highlight] === undefined) {
          pick(completion.from)
        } else if (results[highlight] ?? results[0]) {
          pick(results[highlight] ?? results[0])
        }
        break
      }
      case 'Escape':
        setOpen(false)
        break
    }
  }

  const showGhost = completion !== null

  return (
    <div className="search-card">
      <svg className="search-icon" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4">
        <circle cx="11" cy="11" r="7" />
        <path d="m20 20-3.5-3.5" />
      </svg>
      <div className="typeahead-wrap">
        <input
          ref={inputRef}
          className="search-input"
          placeholder="Search any place — city, town, village…"
          value={q}
          onChange={(e) => onChange(e.target.value)}
          aria-label="Search for a place"
          onFocus={() => results.length > 0 && setOpen(true)}
          onBlur={() => setTimeout(() => setOpen(false), 150)}
          onKeyDown={onKeyDown}
          autoComplete="off"
          spellCheck={false}
        />
        {showGhost && (
          <div className="typeahead-ghost" aria-hidden="true">
            <span className="ghost-hidden">{q}</span>
            <span className="ghost-rest">{completion!.rest}</span>
          </div>
        )}
      </div>
      {open && results.length > 0 && (
        <div className="search-results">
          {results.map((r, i) => (
            <button
              key={r.id}
              className={`search-result${i === highlight ? ' highlighted' : ''}`}
              onMouseDown={(e) => e.preventDefault()}
              onMouseEnter={() => setHighlight(i)}
              onClick={() => pick(r)}
            >
              <span>{highlightName(r.name, q)}</span>
              <small>{[r.admin1, r.country].filter(Boolean).join(', ')}</small>
            </button>
          ))}
          <div className="search-hint">
            <kbd>↑</kbd><kbd>↓</kbd> navigate · <kbd>Tab</kbd> complete · <kbd>Enter</kbd> select
          </div>
        </div>
      )}
    </div>
  )
}

function highlightName(name: string, q: string) {
  const t = q.trim()
  if (!t) return name
  const idx = name.toLowerCase().indexOf(t.toLowerCase())
  if (idx < 0) return name
  return (
    <>
      {name.slice(0, idx)}
      <b className="match">{name.slice(idx, idx + t.length)}</b>
      {name.slice(idx + t.length)}
    </>
  )
}
