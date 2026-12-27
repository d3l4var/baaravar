import { useContext, useEffect } from 'react'
import { HelpContext } from '../HelpContext'

interface Props {
  title: string
  /** کارهایی که کاربر در این بخش می‌تواند انجام دهد */
  can: string[]
  /** تأثیر بخش‌های دیگر بر این بخش */
  inputs: string[]
  /** تأثیر این بخش بر بخش‌های دیگر */
  outputs: string[]
  /** نکتهٔ تکمیلی که در پایین راهنما نمایش داده می‌شود */
  note?: string
}

/**
 * راهنمای درون‌بخشی: محتوای راهنمای هر صفحه را به سربرگ (کنار برند) ثبت می‌کند.
 * با باز شدن راهنما، فضای بخش بلور می‌شود و متن راهنما در وسط بخش نمایش داده می‌شود.
 */
export default function PageHelp({ title, can, inputs, outputs, note }: Props) {
  const { setHelp } = useContext(HelpContext)
  const canKey = JSON.stringify(can)
  const inputsKey = JSON.stringify(inputs)
  const outputsKey = JSON.stringify(outputs)

  useEffect(() => {
    setHelp({
      title,
      can: JSON.parse(canKey) as string[],
      inputs: JSON.parse(inputsKey) as string[],
      outputs: JSON.parse(outputsKey) as string[],
      note,
    })
    return () => setHelp(null)
  }, [title, canKey, inputsKey, outputsKey, note, setHelp])

  return null
}
