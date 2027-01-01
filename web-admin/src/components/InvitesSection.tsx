import {
  CheckCircle2,
  Clock3,
  KeyRound,
  LoaderCircle,
  Plus,
  Ticket,
  UserPlus,
} from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { errorMessage } from '../api/client'
import type { AdminApi, AdminInvite } from '../api/types'
import { ADMIN_INVITE_DURATION_OPTIONS } from '../lib/constants'
import { formatNumber, formatTimestamp, inviteDurationLabel } from '../lib/format'
import { CopyButton } from './CopyButton'
import { ErrorBanner } from './ErrorBanner'
import { StatusBadge } from './StatusBadge'

interface InvitesSectionProps {
  client: AdminApi
  invites: AdminInvite[]
  total: number
  hasLoaded: boolean
  isLoading: boolean
  isLoadingMore: boolean
  hasMore: boolean
  error: string | null
  onRetry: () => void
  onLoadMore: () => void
  onInviteCreated: () => void
}

export function InvitesSection({
  client,
  invites,
  total,
  hasLoaded,
  isLoading,
  isLoadingMore,
  hasMore,
  error,
  onRetry,
  onLoadMore,
  onInviteCreated,
}: InvitesSectionProps) {
  return (
    <section id="invites" className="section invites-section" aria-labelledby="invites-title">
      <div className="section-heading">
        <div>
          <span className="section-heading__eyebrow">Доступ пользователей</span>
          <h2 id="invites-title">Приглашения</h2>
          <p>
            Создавайте одноразовые коды для закрытой регистрации и следите за их
            использованием.
          </p>
        </div>
      </div>

      <div className="invites-layout">
        <InviteCreatePanel client={client} onCreated={onInviteCreated} />
        <InviteHistoryPanel
          invites={invites}
          total={total}
          hasLoaded={hasLoaded}
          isLoading={isLoading}
          isLoadingMore={isLoadingMore}
          hasMore={hasMore}
          error={error}
          onRetry={onRetry}
          onLoadMore={onLoadMore}
        />
      </div>
    </section>
  )
}

function InviteCreatePanel({
  client,
  onCreated,
}: {
  client: AdminApi
  onCreated: () => void
}) {
  const [hours, setHours] = useState<number>(72)
  const [isCreating, setIsCreating] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [created, setCreated] = useState<AdminInvite | null>(null)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (isCreating) return
    setIsCreating(true)
    setError(null)
    setCreated(null)
    try {
      const invite = await client.createInvite(hours)
      setCreated(invite)
      onCreated()
    } catch (caught) {
      setError(errorMessage(caught, 'Не удалось создать приглашение.'))
    } finally {
      setIsCreating(false)
    }
  }

  return (
    <article className="panel invite-create">
      <header className="panel__header">
        <div>
          <span className="panel__eyebrow">
            <UserPlus size={15} aria-hidden="true" />
            Новый доступ
          </span>
          <h3>Создать приглашение</h3>
          <p>Код действует выбранный срок и срабатывает только один раз.</p>
        </div>
      </header>

      <form className="invite-form" onSubmit={handleSubmit}>
        <fieldset className="invite-form__fieldset" disabled={isCreating}>
          <legend>Срок действия</legend>
          <div className="chip-grid">
            {ADMIN_INVITE_DURATION_OPTIONS.map((option) => (
              <button
                key={option}
                type="button"
                className={`choice-chip${hours === option ? ' choice-chip--selected' : ''}`}
                aria-pressed={hours === option}
                onClick={() => {
                  setHours(option)
                  if (error) setError(null)
                }}
              >
                <Clock3 size={14} aria-hidden="true" />
                {inviteDurationLabel(option)}
              </button>
            ))}
          </div>
        </fieldset>

        <button
          type="submit"
          className="button button--primary button--wide"
          disabled={isCreating}
        >
          {isCreating ? (
            <>
              <LoaderCircle className="spin" size={18} aria-hidden="true" />
              Создаём приглашение…
            </>
          ) : (
            <>
              <Plus size={18} aria-hidden="true" />
              Создать приглашение
            </>
          )}
        </button>
      </form>

      {error ? <ErrorBanner message={error} /> : null}

      {created ? (
        <div className="created-invite" role="status">
          <div className="created-invite__title">
            <CheckCircle2 size={20} aria-hidden="true" />
            <strong>Приглашение создано</strong>
          </div>
          <code className="invite-code invite-code--large">{created.code}</code>
          <p className="created-invite__expiry">
            Действует до {formatTimestamp(created.expiresAt)}
          </p>
          <CopyButton
            text={created.code}
            ariaLabel="Скопировать созданный код приглашения"
            label="Скопировать код"
          />
        </div>
      ) : null}

      <div className="invite-create__hint">
        <KeyRound size={15} aria-hidden="true" />
        <span>Передайте код новому пользователю для регистрации в приложении.</span>
      </div>
    </article>
  )
}

function InviteHistoryPanel({
  invites,
  total,
  hasLoaded,
  isLoading,
  isLoadingMore,
  hasMore,
  error,
  onRetry,
  onLoadMore,
}: {
  invites: AdminInvite[]
  total: number
  hasLoaded: boolean
  isLoading: boolean
  isLoadingMore: boolean
  hasMore: boolean
  error: string | null
  onRetry: () => void
  onLoadMore: () => void
}) {
  return (
    <article className="panel invite-history" aria-labelledby="invite-history-title">
      <header className="panel__header panel__header--row">
        <div>
          <span className="panel__eyebrow">
            <Ticket size={15} aria-hidden="true" />
            Журнал
          </span>
          <h3 id="invite-history-title">История приглашений</h3>
        </div>
        <span className="panel__pill" aria-live="polite">
          {formatNumber(invites.length)} из {formatNumber(total)}
        </span>
      </header>

      {error ? <ErrorBanner message={error} onRetry={onRetry} /> : null}

      {isLoading && invites.length === 0 ? <InviteRowsSkeleton /> : null}

      {!isLoading && hasLoaded && invites.length === 0 && !error ? (
        <div className="empty-state">
          <span className="empty-state__icon" aria-hidden="true">
            <Ticket size={24} />
          </span>
          <div>
            <strong>Приглашений пока нет</strong>
            <p>Создайте первый код — он появится в этом журнале.</p>
          </div>
        </div>
      ) : null}

      {invites.length > 0 ? (
        <>
          <div className="invite-list">
            {invites.map((invite) => (
              <InviteRow key={invite.code} invite={invite} />
            ))}
          </div>
          {hasMore ? (
            <button
              type="button"
              className="button button--secondary button--wide"
              onClick={onLoadMore}
              disabled={isLoadingMore || isLoading}
            >
              {isLoadingMore ? (
                <>
                  <LoaderCircle className="spin" size={17} aria-hidden="true" />
                  Загружаем…
                </>
              ) : (
                <>Показать ещё</>
              )}
            </button>
          ) : null}
        </>
      ) : null}
    </article>
  )
}

function InviteRow({ invite }: { invite: AdminInvite }) {
  const usedAt = invite.usedAt || ''
  const details: string[] = []
  if (invite.createdByUsername) details.push(`Создал: ${invite.createdByUsername}`)
  if (invite.usedByUsername) details.push(`Использовал: ${invite.usedByUsername}`)
  if (invite.status === 'used' && usedAt) {
    details.push(`Использовано: ${formatTimestamp(usedAt)}`)
  } else {
    details.push(`Действует до: ${formatTimestamp(invite.expiresAt)}`)
  }
  if (invite.createdAt) details.push(`Создано: ${formatTimestamp(invite.createdAt)}`)

  return (
    <div className="invite-row">
      <div className="invite-row__main">
        <div className="invite-row__code">
          <code className="invite-code">{invite.code}</code>
          <StatusBadge status={invite.status} />
        </div>
        <div className="invite-row__details">
          {details.map((line) => (
            <span key={line}>{line}</span>
          ))}
        </div>
      </div>
      {invite.status === 'active' ? (
        <CopyButton
          text={invite.code}
          ariaLabel={`Скопировать код приглашения ${invite.code}`}
          compact
        />
      ) : null}
    </div>
  )
}
export function InviteRowsSkeleton() {
  return (
    <div className="invite-list" aria-label="Загрузка приглашений" role="status">
      {Array.from({ length: 4 }, (_, index) => (
        <div key={index} className="invite-row invite-row--skeleton">
          <div className="skeleton skeleton--line skeleton--code" />
          <div className="skeleton skeleton--line skeleton--meta" />
        </div>
      ))}
      <span className="sr-only">Загружаем приглашения…</span>
    </div>
  )
}

