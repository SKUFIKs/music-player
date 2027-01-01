import { act, fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { App } from './App'
import { ApiError } from './api/client'
import { adminSession, makeOverview } from './test/fixtures'
import { FakeAdminClient } from './test/fakeClient'

describe('App authentication flow', () => {
  it('logs in an administrator, opens the dashboard and logs out', async () => {
    const client = new FakeAdminClient()
    render(<App client={client} />)

    expect(
      await screen.findByRole('heading', { name: 'Вход в админ-панель' }),
    ).toBeInTheDocument()

    fireEvent.change(screen.getByLabelText('Логин'), { target: { value: '  root  ' } })
    fireEvent.change(screen.getByLabelText('Пароль'), { target: { value: 'secret' } })
    fireEvent.click(screen.getByRole('button', { name: 'Войти' }))

    expect(await screen.findByText('Track 1')).toBeInTheDocument()
    expect(client.loginCalls).toEqual([{ username: 'root', password: 'secret' }])

    fireEvent.click(screen.getByRole('button', { name: 'Выйти из аккаунта' }))

    expect(
      await screen.findByRole('heading', { name: 'Вход в админ-панель' }),
    ).toBeInTheDocument()
    expect(client.logoutCalls).toBe(1)
  })

  it('validates empty credentials without calling the API', async () => {
    const client = new FakeAdminClient()
    render(<App client={client} />)
    await screen.findByRole('heading', { name: 'Вход в админ-панель' })

    fireEvent.click(screen.getByRole('button', { name: 'Войти' }))

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Введите логин и пароль администратора.',
    )
    expect(client.loginCalls).toHaveLength(0)
  })

  it('shows the API error when the account is not an administrator', async () => {
    const client = new FakeAdminClient()
    client.loginHandler = async () => {
      throw new ApiError(
        403,
        'ADMIN_REQUIRED',
        'Недостаточно прав: вход разрешён только администратору.',
      )
    }
    render(<App client={client} />)
    await screen.findByRole('heading', { name: 'Вход в админ-панель' })

    fireEvent.change(screen.getByLabelText('Логин'), { target: { value: 'alice' } })
    fireEvent.change(screen.getByLabelText('Пароль'), { target: { value: 'secret' } })
    fireEvent.click(screen.getByRole('button', { name: 'Войти' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Недостаточно прав: вход разрешён только администратору.',
    )
    expect(
      screen.queryByRole('heading', { name: 'Обзор прослушиваний' }),
    ).not.toBeInTheDocument()
  })

  it('restores a saved admin session and returns to login when it is invalidated', async () => {
    const client = new FakeAdminClient()
    client.storedSession = adminSession
    client.verifySessionHandler = async () => adminSession
    client.overviewHandler = async (days) => makeOverview(days)

    render(<App client={client} />)

    expect(await screen.findByText('Track 1')).toBeInTheDocument()
    expect(client.verifySessionCalls).toBe(1)

    act(() => {
      client.emitInvalidated()
    })

    expect(
      await screen.findByRole('heading', { name: 'Вход в админ-панель' }),
    ).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent(
      'Сессия истекла. Войдите снова.',
    )
  })
})
