// Light / dark theme. The active theme lives on <html data-theme>, set by an
// inline script in index.html before first paint; CSS does almost all of the
// work through custom properties. This context is for the few things CSS
// cannot reach: canvas painters and the map style.

import { createContext, useContext } from 'react'

export type Theme = 'dark' | 'light'

const KEY = 'aquasense-theme'
const CHROME: Record<Theme, string> = { dark: '#060b11', light: '#f1f5f7' }

export const ThemeContext = createContext<Theme>('dark')
export const useTheme = (): Theme => useContext(ThemeContext)

export function currentTheme(): Theme {
  return document.documentElement.dataset.theme === 'light' ? 'light' : 'dark'
}

export function applyTheme(theme: Theme) {
  document.documentElement.dataset.theme = theme
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', CHROME[theme])
  try {
    localStorage.setItem(KEY, theme)
  } catch {
    /* private mode: the choice just won't persist */
  }
}
