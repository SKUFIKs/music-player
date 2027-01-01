import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import { adminUser, makeInvite, makeInvitePage, makeOverview } from '../test/fixtures'
import { FakeAdminClient } from '../test/fakeClient'
import { DailyActivityChart } from './DailyActivityChart'
import { Dashboard } from './Dashboard'

function renderDashboard(client: FakeAdminClient) {
  return render(
    <Dashboard client={client} user={adminUser} onLogout={() => undefined} />,
  )
}

describe('Dashboard', () => {
  it('loads metrics, chart, top tracks and invites for the default period', async () => {
    const client = new FakeAdminClient()
    client.invitesHandler = async (limit, offset) =>
      makeInvitePage([makeInvite('INV-1'), makeInvite('INV-2', 'used')], 2, limit, offset)

    renderDashboard(client)

    expect(await screen.findByText('Track 1')).toBeInTheDocument()
    expect(screen.getByText('Активные слушатели')).toBeInTheDocument()
    expect(screen.getByText('43 мин')).toBeInTheDocument()
    expect(screen.getByText('INV-1')).toBeInTheDocument()
    expect(screen.getByText('Использовано')).toBeInTheDocument()
    expect(
      screen.getByRole('img', { name: /График активности по дням/ }),
    ).toBeInTheDocument()
    expect(screen.getAllByTestId('activity-bar')).toHaveLength(3)
    expect(client.overviewCalls).toEqual([30])
    expect(client.invitesCalls).toEqual([[20, 0]])
  })

  it('reloads the overview when the admin selects another period', async () => {
    const client = new FakeAdminClient()
    renderDashboard(client)
    await screen.findByText('Track 1')

    client.overviewHandler = async (days) =>
      makeOverview(days, {
        totalEvents: 77,
        activeListeners: 7,
      })
    const periodGroup = screen.getByRole('group', { name: 'Период аналитики' })
    fireEvent.click(within(periodGroup).getByRole('button', { name: '7 дней' }))

    await waitFor(() => expect(client.overviewCalls).toEqual([30, 7]))
    expect(await screen.findByText('77')).toBeInTheDocument()
    expect(
      within(periodGroup).getByRole('button', { name: '7 дней' }),
    ).toHaveAttribute('aria-pressed', 'true')
  })

  it('shows an overview error and recovers after retry', async () => {
    const client = new FakeAdminClient()
    let fail = true
    client.overviewHandler = async (days) => {
      if (fail) {
        throw new ApiError(500, 'INTERNAL_ERROR', 'Сервер временно недоступен')
      }
      return makeOverview(days)
    }
    renderDashboard(client)

    expect(await screen.findByText('Сервер временно недоступен')).toBeInTheDocument()
    fail = false
    fireEvent.click(screen.getByRole('button', { name: 'Повторить' }))

    expect(await screen.findByText('Активные слушатели')).toBeInTheDocument()
    expect(client.overviewCalls).toEqual([30, 30])
  })

  it('tracks the server offset when a new invite appears before loading more', async () => {
    const client = new FakeAdminClient()
    let newInviteCreated = false
    client.invitesHandler = async (limit, offset) => {
      if (offset === 0) {
        return makeInvitePage(
          [makeInvite('INV-1'), makeInvite('INV-2')],
          3,
          limit,
          offset,
        )
      }
      if (offset === 2 && newInviteCreated) {
        return makeInvitePage(
          [makeInvite('INV-2'), makeInvite('INV-3')],
          4,
          limit,
          offset,
        )
      }
      throw new Error(`Unexpected invites offset ${offset}`)
    }
    renderDashboard(client)
    await screen.findByText('INV-1')

    expect(screen.getByRole('button', { name: 'Показать ещё' })).toBeInTheDocument()
    newInviteCreated = true
    fireEvent.click(screen.getByRole('button', { name: 'Показать ещё' }))

    await waitFor(() =>
      expect(client.invitesCalls).toEqual([
        [20, 0],
        [20, 2],
      ]),
    )
    expect(await screen.findByText('INV-3')).toBeInTheDocument()
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Показать ещё' }),
      ).not.toBeInTheDocument(),
    )
  })

  it('creates and copies an invite, then refreshes the history', async () => {
    const client = new FakeAdminClient()
    let createdHours = 0
    client.invitesHandler = async (limit, offset) => {
      const items =
        client.createInviteCalls.length === 0
          ? [makeInvite('INV-1')]
          : [makeInvite('INV-NEW'), makeInvite('INV-1')]
      return makeInvitePage(items, items.length, limit, offset)
    }
    client.createInviteHandler = async (hours) => {
      createdHours = hours
      return makeInvite('INV-NEW')
    }
    const copyMock = vi.fn<(text: string) => Promise<void>>().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: copyMock },
      configurable: true,
    })

    renderDashboard(client)
    await screen.findByText('INV-1')

    const durationGroup = screen.getByRole('group', { name: 'Срок действия' })
    fireEvent.click(within(durationGroup).getByRole('button', { name: '7 дней' }))
    fireEvent.click(screen.getByRole('button', { name: 'Создать приглашение' }))

    expect(await screen.findByText('Приглашение создано')).toBeInTheDocument()
    expect(createdHours).toBe(168)
    expect(await screen.findAllByText('INV-NEW')).not.toHaveLength(0)
    await waitFor(() =>
      expect(client.invitesCalls).toEqual([
        [20, 0],
        [20, 0],
      ]),
    )

    fireEvent.click(
      screen.getByRole('button', { name: 'Скопировать созданный код приглашения' }),
    )
    await waitFor(() => expect(copyMock).toHaveBeenCalledWith('INV-NEW'))
    expect(await screen.findByRole('button', { name: 'Скопировано' })).toBeInTheDocument()
  })

  it('shows an invite creation error without replacing the created banner', async () => {
    const client = new FakeAdminClient()
    client.invitesHandler = async (limit, offset) =>
      makeInvitePage([makeInvite('INV-1')], 1, limit, offset)
    client.createInviteHandler = async () => {
      throw new ApiError(500, 'INTERNAL_ERROR', 'Приглашение не создано')
    }

    renderDashboard(client)
    await screen.findByText('INV-1')
    fireEvent.click(screen.getByRole('button', { name: 'Создать приглашение' }))

    expect(await screen.findByText('Приглашение не создано')).toBeInTheDocument()
    expect(screen.queryByText('Приглашение создано')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Создать приглашение' })).toBeEnabled()
  })

  it('renders the empty chart state', () => {
    render(<DailyActivityChart daily={[]} periodFrom="" periodTo="" />)
    expect(screen.getByText('Нет данных для графика')).toBeInTheDocument()
  })
})
