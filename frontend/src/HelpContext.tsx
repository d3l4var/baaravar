import { createContext } from 'react'

export interface HelpContent {
  title: string
  /** کارهایی که کاربر در این بخش می‌تواند انجام دهد */
  can: string[]
  /** تأثیر بخش‌های دیگر بر این بخش */
  inputs: string[]
  /** تأثیر این بخش بر بخش‌های دیگر */
  outputs: string[]
  note?: string
}

export const HelpContext = createContext<{ setHelp: (help: HelpContent | null) => void }>({
  setHelp: () => undefined,
})
