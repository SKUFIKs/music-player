import {
  ArrowRight,
  CircleAlert,
  Eye,
  EyeOff,
  LoaderCircle,
  LockKeyhole,
  Music2,
  ShieldCheck,
} from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { errorMessage } from '../api/client'
import type { AdminClientContract, StoredSession } from '../api/types'

interface LoginPageProps {
  client: AdminClientContract
  notice: string | null
  onLoggedIn: (session: StoredSession) => void
}

export function LoginPage({ client, notice, onLoggedIn }: LoginPageProps) {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (isSubmitting) return

    const trimmedUsername = username.trim()
    if (!trimmedUsername || !password) {
      setError('Введите логин и пароль администратора.')
      return
    }

    setIsSubmitting(true)
    setError(null)
    try {
      const session = await client.login(trimmedUsername, password)
      onLoggedIn(session)
    } catch (caught) {
      setError(errorMessage(caught, 'Не удалось войти. Попробуйте ещё раз.'))
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <main className="login-page">
      <div className="login-page__glow login-page__glow--one" aria-hidden="true" />
      <div className="login-page__glow login-page__glow--two" aria-hidden="true" />

      <section className="login-card" aria-labelledby="login-title">
        <div className="brand brand--login">
          <span className="brand__mark" aria-hidden="true">
            <Music2 size={22} />
          </span>
          <span className="brand__text">
            <span className="brand__name">Music Player</span>
            <span className="brand__caption">Administration</span>
          </span>
        </div>

        <div className="login-card__heading">
          <span className="login-card__eyebrow">
            <LockKeyhole size={14} aria-hidden="true" />
            Защищённый раздел
          </span>
          <h1 id="login-title">Вход в админ-панель</h1>
          <p>
            Мониторинг прослушиваний, аналитика и приглашения для закрытой регистрации.
          </p>
        </div>

        {notice ? (
          <div className="info-banner" role="status">
            <CircleAlert size={18} aria-hidden="true" />
            <span>{notice}</span>
          </div>
        ) : null}

        <form className="login-form" onSubmit={handleSubmit} noValidate>
          <div className="field">
            <label htmlFor="admin-username">Логин</label>
            <input
              id="admin-username"
              name="username"
              type="text"
              autoComplete="username"
              placeholder="Имя администратора"
              value={username}
              onChange={(event) => {
                setUsername(event.target.value)
                if (error) setError(null)
              }}
              disabled={isSubmitting}
            />
          </div>

          <div className="field">
            <label htmlFor="admin-password">Пароль</label>
            <div className="password-field">
              <input
                id="admin-password"
                name="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete="current-password"
                placeholder="Пароль"
                value={password}
                onChange={(event) => {
                  setPassword(event.target.value)
                  if (error) setError(null)
                }}
                disabled={isSubmitting}
              />
              <button
                type="button"
                className="password-toggle"
                onClick={() => setShowPassword((value) => !value)}
                aria-label={showPassword ? 'Скрыть пароль' : 'Показать пароль'}
              >
                {showPassword ? (
                  <EyeOff size={18} aria-hidden="true" />
                ) : (
                  <Eye size={18} aria-hidden="true" />
                )}
              </button>
            </div>
          </div>

          {error ? (
            <div className="form-error" role="alert">
              <CircleAlert size={17} aria-hidden="true" />
              <span>{error}</span>
            </div>
          ) : null}

          <button type="submit" className="button button--primary button--wide" disabled={isSubmitting}>
            {isSubmitting ? (
              <>
                <LoaderCircle className="spin" size={18} aria-hidden="true" />
                Проверяем доступ…
              </>
            ) : (
              <>
                Войти
                <ArrowRight size={18} aria-hidden="true" />
              </>
            )}
          </button>
        </form>

        <div className="login-card__footnote">
          <ShieldCheck size={16} aria-hidden="true" />
          <span>
            Доступ только для роли <strong>admin</strong>. Токены хранятся в памяти вкладки
            и очищаются при её закрытии.
          </span>
        </div>
      </section>
    </main>
  )
}
