import { useContext, useEffect } from 'react'
import { HelpContext } from '../HelpContext'

interface Props {
  title: string
  /** کارهایی که کاربر می‌تواند در این بخش انجام دهد */
  can: string[]
  /** تأثیر سایر بخش‌ها بر این بخش */
  affectedBy: string[]
  /** تأثیر این بخش بر سایر بخش‌ها */
  affects: string[]
  /** نکتهٔ تکمیلی */
  note?: string
}

/**
 * راهنمای درون‌بخشی: محتوای راهنمای هر صفحه را به سربرگ ثبت می‌کند.
 * با زدن کلید «راهنما» فضای بخش ۱۰٪ بلور می‌شود و راهنما در مرکز نمایش داده می‌شود.
 */
export default function PageHelp({ title, can, affectedBy, affects, note }: Props) {
  const { setHelp } = useContext(HelpContext)
  const key = JSON.stringify({ can, affectedBy, affects })

  useEffect(() => {
    const parsed = JSON.parse(key) as { can: string[]; affectedBy: string[]; affects: string[] }
    setHelp({ title, can: parsed.can, affectedBy: parsed.affectedBy, affects: parsed.affects, note })
    return () => setHelp(null)
  }, [title, key, note, setHelp])

  return null
}
