import { createContext } from 'react'

export interface HelpContent {
  title: string
  can: string[]
  affectedBy: string[]
  affects: string[]
  note?: string
}

export const HelpContext = createContext<{ setHelp: (help: HelpContent | null) => void }>({
  setHelp: () => undefined,
})
