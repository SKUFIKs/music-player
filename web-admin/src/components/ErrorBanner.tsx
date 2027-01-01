import { AlertTriangle, RefreshCw } from 'lucide-react'

interface ErrorBannerProps {
  message: string
  onRetry?: () => void
  retryLabel?: string
}

export function ErrorBanner({
  message,
  onRetry,
  retryLabel = 'Повторить',
}: ErrorBannerProps) {
  return (
    <div className="error-banner" role="alert">
      <AlertTriangle size={19} aria-hidden="true" />
      <span className="error-banner__text">{message}</span>
      {onRetry ? (
        <button type="button" className="button button--small button--danger-ghost" onClick={onRetry}>
          <RefreshCw size={15} aria-hidden="true" />
          {retryLabel}
        </button>
      ) : null}
    </div>
  )
}
