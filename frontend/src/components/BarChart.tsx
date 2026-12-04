interface BarItem {
  label: string
  value: number
}

interface Props {
  items: BarItem[]
  /** قالب‌بندی مبلغ برای tooltip و برچسب */
  format: (v: number) => string
  color?: string
  height?: number
}

/**
 * نمودار میله‌ای ساده SVG — بدون کتابخانه خارجی.
 * مقادیر منفی (زیان) زیر خط صفر رسم می‌شوند.
 */
export default function BarChart({ items, format, color = '#2563eb', height = 260 }: Props) {
  const width = 640
  const padTop = 16
  const padBottom = 44
  const padLeft = 8
  const padRight = 8
  const plotH = height - padTop - padBottom
  const plotW = width - padLeft - padRight

  if (items.length === 0) return <p className="muted">داده‌ای برای نمایش نیست.</p>

  const maxAbs = Math.max(...items.map((i) => Math.abs(i.value)), 1)
  const hasNegative = items.some((i) => i.value < 0)
  const zeroY = hasNegative ? padTop + plotH / 2 : padTop + plotH
  const scale = hasNegative ? plotH / 2 / maxAbs : plotH / maxAbs

  const slot = plotW / items.length
  const barW = Math.min(slot * 0.6, 72)

  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      role="img"
      aria-label="نمودار میله‌ای"
      style={{ width: '100%', height: 'auto', direction: 'ltr' }}
    >
      <line x1={padLeft} x2={width - padRight} y1={zeroY} y2={zeroY} stroke="#cbd5e1" strokeWidth={1} />
      {items.map((item, i) => {
        const h = Math.abs(item.value) * scale
        const x = padLeft + i * slot + (slot - barW) / 2
        const y = item.value >= 0 ? zeroY - h : zeroY
        const label = item.label.length > 12 ? `${item.label.slice(0, 11)}…` : item.label
        return (
          <g key={`${item.label}-${i}`}>
            <rect
              x={x}
              y={y}
              width={barW}
              height={Math.max(h, 1)}
              rx={4}
              fill={item.value >= 0 ? color : '#dc2626'}
              opacity={0.9}
            >
              <title>{`${item.label}: ${format(item.value)}`}</title>
            </rect>
            <text
              x={x + barW / 2}
              y={padTop + height - padBottom + 18}
              textAnchor="middle"
              fontSize={11}
              fill="#475569"
            >
              {label}
            </text>
          </g>
        )
      })}
    </svg>
  )
}
