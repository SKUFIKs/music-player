import type { ReactNode } from 'react'

type MetricTone = 'violet' | 'teal' | 'green' | 'amber' | 'rose' | 'blue' | 'indigo' | 'slate'

interface MetricCardProps {
  label: string
  value: string
  hint: string
  icon: ReactNode
  tone: MetricTone
}

export function MetricCard({ label, value, hint, icon, tone }: MetricCardProps) {
  return (
    <article className={`metric-card metric-card--${tone}`}>
      <div className="metric-card__top">
        <span className="metric-card__label">{label}</span>
        <span className="metric-card__icon" aria-hidden="true">
          {icon}
        </span>
      </div>
      <strong className="metric-card__value">{value}</strong>
      <span className="metric-card__hint">{hint}</span>
    </article>
  )
}
