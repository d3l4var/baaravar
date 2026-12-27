import type { SVGProps } from 'react'

export type NavIconName =
  | 'dashboard' | 'sales' | 'invoices' | 'purchases' | 'products'
  | 'stocktake' | 'cheques' | 'contacts' | 'cash' | 'expenses'
  | 'settings' | 'reports' | 'operations' | 'inventory' | 'finance'
  | 'analysis' | 'management'

type IconDrawing = {
  paths: string[]
  circles?: Array<[number, number, number]>
  rects?: Array<[number, number, number, number, number]>
}

const drawings: Record<NavIconName, IconDrawing> = {
  dashboard: { paths: ['M4 13.5 12 4l8 9.5', 'M6.5 12v7h11v-7', 'M10 19v-4h4v4', 'M4 20h16'] },
  sales: { paths: ['M4 5h2l2.1 10.1a2 2 0 0 0 2 1.6h6.8a2 2 0 0 0 1.9-1.4L21 9H7', 'M10 20h.01', 'M17 20h.01', 'M10 11h7', 'M13.5 8v6'] , circles: [[10,20,1],[17,20,1]] },
  invoices: { paths: ['M7 3.8h7l4 4V20H7z', 'M14 4v4h4', 'M10 12h5', 'M10 15h5', 'm10 18 1.5 1.5L15 16.8'] },
  purchases: { paths: ['M4 6h16', 'M6 6v12h12V6', 'M9 10h6', 'M12 9v7', 'm9.5 13 2.5 3 2.5-3'] },
  products: { paths: ['M3.5 8 12 3.8 20.5 8 12 12.2z', 'M3.5 8v9L12 21l8.5-4V8', 'M12 12.2V21', 'M7.5 6 16 10.2'] },
  stocktake: { paths: ['M8 4.5h8', 'M9 3h6v3H9z', 'M6 5.5H4.5v15h15v-15H18', 'm8 13 2.5 2.5 5.5-6'] },
  cheques: { paths: ['M3.5 6.5h17v11h-17z', 'M3.5 10h17', 'M7 14h4', 'M16.5 14h.01', 'M7 4v2.5', 'M17 4v2.5'] },
  contacts: { paths: ['M4 19c.5-3.1 2.8-4.8 5.5-4.8S14.5 15.9 15 19', 'M14.5 5.2a4 4 0 0 1 0 7.6', 'M17 14.5c1.7.7 2.7 2.1 3 4.5'], circles: [[9.5,9,3.2]] },
  cash: { paths: ['M3.5 7h16a1.5 1.5 0 0 1 1.5 1.5v9a1.5 1.5 0 0 1-1.5 1.5h-16A1.5 1.5 0 0 1 2 17.5v-9A1.5 1.5 0 0 1 3.5 7z', 'M3 7V5.5A1.5 1.5 0 0 1 4.5 4H18', 'M15 12h6', 'M16.5 12h.01'], circles: [[15.5,12,1.5]] },
  expenses: { paths: ['M6 3.5h12v17l-3-2-3 2-3-2-3 2z', 'M9 8h6', 'M9 11.5h6', 'M9 15h3'] },
  settings: { paths: ['M4 6h16', 'M4 12h16', 'M4 18h16'], circles: [[9,6,2],[15,12,2],[11,18,2]] },
  reports: { paths: ['M4 20V4', 'M4 20h17', 'M7.5 16v-4', 'M12 16V8', 'M16.5 16V5', 'm6 9 5-4 4 2 4-4'] },
  operations: { paths: ['M4 8h14', 'm14 4 4 4-4 4', 'M20 16H6', 'm10 12-4 4 4 4'] },
  inventory: { paths: ['M3.5 8 12 3.8 20.5 8 12 12.2z', 'M3.5 8v9L12 21l8.5-4V8', 'M12 12.2V21'] },
  finance: { paths: ['M3 8h18v12H3z', 'M3 8l2-4h14l2 4', 'M7 12h10', 'M7 16h4'] },
  analysis: { paths: ['M4 19V5', 'M4 19h17', 'm7 15 4-4 3 2 5-7', 'M16 6h3v3'] },
  management: { paths: ['M12 3v3', 'M12 18v3', 'M3 12h3', 'M18 12h3', 'm5.6 5.6 2.1 2.1', 'm16.3 16.3 2.1 2.1', 'm18.4 5.6-2.1 2.1', 'm7.7 16.3-2.1 2.1', 'M15.5 12a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0z'] },
}

type Props = SVGProps<SVGSVGElement> & { name: NavIconName }

export default function NavIcon({ name, ...props }: Props) {
  const drawing = drawings[name]
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      focusable="false"
      aria-hidden="true"
      {...props}
    >
      {drawing.paths.map((d, index) => <path d={d} key={index} />)}
      {drawing.circles?.map(([cx, cy, r], index) => <circle cx={cx} cy={cy} r={r} key={index} />)}
      {drawing.rects?.map(([x, y, width, height, rx], index) => <rect x={x} y={y} width={width} height={height} rx={rx} key={index} />)}
    </svg>
  )
}
