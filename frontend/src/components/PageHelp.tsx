import { useContext, useEffect } from 'react'
import { HelpContext } from '../HelpContext'

interface Props {
  title: string
  steps: string[]
  /** نکتهٔ تکمیلی که در پایین راهنما نمایش داده می‌شود */
  note?: string
}

/**
 * راهنمای درون‌بخشی: محتوای راهنمای هر صفحه را به سربرگ (کنار تاریخ) ثبت می‌کند.
 * حباب «راهنما» در سربرگ نمایش داده می‌شود و وضعیت باز/بسته با تغییر صفحه بسته می‌شود.
 */
export default function PageHelp({ title, steps, note }: Props) {
  const { setHelp } = useContext(HelpContext)
  const stepsKey = JSON.stringify(steps)

  useEffect(() => {
    setHelp({ title, steps: JSON.parse(stepsKey) as string[], note })
    return () => setHelp(null)
  }, [title, stepsKey, note, setHelp])

  return null
}
