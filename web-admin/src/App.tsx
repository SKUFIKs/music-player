import { LoaderCircle, Music2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { errorMessage, isAbortError } from './api/client'
import type { AdminClientContract, StoredSession } from './api/types'
import { Dashboard } from './components/Dashboard'
import { LoginPage } from './components/LoginPage'

interface AppProps {
  client: AdminClientContract
}

type AppStatus = 'checking' | 'anonymous' | 'ready'

export function App({ client }: AppProps) {
  const [status, setStatus] = useState<AppStatus>('checking')
  const [session, setSession] = useState<StoredSession | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  useEffect(() => {
    let active = true
    const unsubscribe = client.onSessionInvalidated(() => {
      if (!active) return
      setSession(null)
      setStatus('anonymous')
      setNotice('Сессия истекла. Войдите снова.')
    })

    const stored = client.restoreSession()
    if (!stored) {
      setStatus('anonymous')
      return () => {
        active = false
        unsubscribe()
      }
    }

    client
      .verifySession()
      .then((verified) => {
        if (!active) return
        setSession(verified)
        setStatus('ready')
      })
      .catch((caught: unknown) => {
        if (!active || isAbortError(caught)) return
        client.logout()
        setSession(null)
        setStatus('anonymous')
        setNotice(errorMessage(caught, 'Не удалось проверить сессию. Войдите снова.'))
      })

    return () => {
      active = false
      unsubscribe()
    }
  }, [client])

  function handleLoggedIn(nextSession: StoredSession) {
    setSession(nextSession)
    setNotice(null)
    setStatus('ready')
  }

  function handleLogout() {
    client.logout()
    setSession(null)
    setNotice(null)
    setStatus('anonymous')
  }

  if (status === 'checking') {
    return (
      <main className="splash-screen" role="status">
        <div className="brand brand--splash">
          <span className="brand__mark" aria-hidden="true">
            <Music2 size={22} />
          </span>
          <span className="brand__text">
            <span className="brand__name">Music Player</span>
            <span className="brand__caption">Admin Panel</span>
          </span>
        </div>
        <LoaderCircle className="spin" size={24} aria-hidden="true" />
        <span>Проверяем сессию…</span>
      </main>
    )
  }

  if (status === 'anonymous' || !session) {
    return <LoginPage client={client} notice={notice} onLoggedIn={handleLoggedIn} />
  }

  return (
    <Dashboard
      key={session.user.id}
      client={client}
      user={session.user}
      onLogout={handleLogout}
    />
  )
}
