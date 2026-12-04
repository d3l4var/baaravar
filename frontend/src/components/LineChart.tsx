interface Point {
  label: string
  value: number
}

interface Props {
  points: Point[]
  format: (v: number) => string
  color?: string
  height?: number
}

/**
 * نمودار خطی ساده SVG — بدون کتابخانه خارجی.
 * محور افقی برچسب ماه‌های شمسی و محور عمودی مبلغ است.
 */
export default function LineChart({ points, format, color = '#0f766e', height = 260 }: Props) {
  const width = 640
  const padTop = 20
  const padBottom = 44
  const padLeft = 12
  const padRight = 12
  const plotW = width - padLeft - padRight
  const plotH = height - padTop - padBottom

  if (points.length === 0) return <p className="muted">داده‌ای برای نمایش نیست.</p>

  const max = Math.max(...points.map((p) => p.value), 1)
  const min = Math.min(...points.map((p) => p.value), 0)
  const span = Math.max(max - min, 1)

  const xAt = (i: number) =>
    points.length === 1 ? padLeft + plotW / 2 : padLeft + (i * plotW) / (points.length - 1)
  const yAt = (v: number) => padTop + plotH - ((v - min) / span) * plotH

  const path = points.map((p, i) => `${i === 0 ? 'M' : 'L'} ${xAt(i)} ${yAt(p.value)}`).join(' ')

  // حداکثر ۶ برچسب افقی تا شلوغ نشود
  const step = Math.ceil(points.length / 6)

  return (
    <svg
      viewBox={`0 0 ${width} ${height}`}
      role="img"
      aria-label="نمودار خطی"
      style={{ width: '100%', height: 'auto', direction: 'ltr' }}
    >
      {[0, 0.25, 0.5, 0.75, 1].map((f) => {
        const y = padTop + plotH * f
        return <line key={f} x1={padLeft} x2={width - padRight} y1={y} y2={y} stroke="#e2e8f0" strokeWidth={1} />
      })}

      <path d={path} fill="none" stroke={color} strokeWidth={2.5} strokeLinejoin="round" />

      {points.map((p, i) => (
        <g key={`${p.label}-${i}`}>
          <circle cx={xAt(i)} cy={yAt(p.value)} r={4} fill="#fff" stroke={color} strokeWidth={2}>
            <title>{`${p.label}: ${format(p.value)}`}</title>
          </circle>
          {i % step === 0 && (
            <text
              x={xAt(i)}
              y={padTop + plotH + 20}
              textAnchor="middle"
              fontSize={11}
              fill="#475569"
            >
              {p.label}
            </text>
          )}
        </g>
      ))}
    </svg>
  )
}
