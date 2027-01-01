import { inviteStatusLabel } from '../lib/format'

interface StatusBadgeProps {
  status: string
}

export function StatusBadge({ status }: StatusBadgeProps) {
  const known = status === 'active' || status === 'used' || status === 'expired'
  const tone = known ? status : 'unknown'
  return (
    <span className={`status-badge status-badge--${tone}`}>
      <span className="status-badge__dot" aria-hidden="true" />
      {inviteStatusLabel(status)}
    </span>
  )
}
