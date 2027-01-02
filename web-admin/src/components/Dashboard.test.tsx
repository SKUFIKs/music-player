import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client'
import {
  adminUser,
  makeInvite,
  makeInvitePage,
  makeListeningEvent,
  makeListeningEventPage,
  makeOverview,
  makeRecommendationSettings,
} from '../test/fixtures'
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
    await waitFor(() => expect(client.recommendationStatsCalls).toEqual([30, 7]))
    await waitFor(() =>
      expect(client.listeningEventsCalls.map((call) => call.days)).toEqual([30, 7]),
    )
    expect(client.listeningEventsCalls.at(-1)).toMatchObject({
      days: 7,
      limit: 25,
      offset: 0,
    })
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

  it('renders hourly activity, top artists and recommendation analytics', async () => {
    const client = new FakeAdminClient()
    renderDashboard(client)

    expect(
      await screen.findByRole('img', { name: /График активности по часам/ }),
    ).toBeInTheDocument()
    expect(screen.getAllByTestId('hourly-bar')).toHaveLength(24)

    const topArtistsPanel = screen
      .getByRole('heading', { name: 'Топ артистов' })
      .closest('article')
    expect(topArtistsPanel).not.toBeNull()
    expect(within(topArtistsPanel!).getByText('Artist Two')).toBeInTheDocument()
    expect(
      within(topArtistsPanel!).getByRole('columnheader', { name: 'Слушатели' }),
    ).toBeInTheDocument()

    expect(
      await screen.findByRole('heading', { name: 'Рекомендации' }),
    ).toBeInTheDocument()
    expect(await screen.findByText('Recommended Track')).toBeInTheDocument()

    const recommendations = screen.getByRole('region', { name: 'Рекомендации' })
    expect(within(recommendations).getByText('Уникальные слушатели')).toBeInTheDocument()
    expect(within(recommendations).getByText('120')).toBeInTheDocument()
    expect(within(recommendations).getByText('Похожие треки')).toBeInTheDocument()
    expect(within(recommendations).getByText('YouTube Related')).toBeInTheDocument()
    expect(
      within(recommendations).getByRole('heading', {
        name: 'Эффективность по источникам',
      }),
    ).toBeInTheDocument()
    expect(
      within(recommendations).getByRole('heading', {
        name: 'Топ рекомендуемых треков',
      }),
    ).toBeInTheDocument()
    expect(
      within(recommendations).getByRole('img', {
        name: /График показов рекомендаций по дням/,
      }),
    ).toBeInTheDocument()
    expect(
      within(recommendations).getAllByTestId('recommendation-daily-bar'),
    ).toHaveLength(2)
  })

  it('downloads listening and recommendation CSV exports', async () => {
    const createObjectUrl = vi.fn(() => 'blob:export')
    const revokeObjectUrl = vi.fn()
    const originalCreate = Object.getOwnPropertyDescriptor(URL, 'createObjectURL')
    const originalRevoke = Object.getOwnPropertyDescriptor(URL, 'revokeObjectURL')
    Object.defineProperty(URL, 'createObjectURL', {
      configurable: true,
      value: createObjectUrl,
    })
    Object.defineProperty(URL, 'revokeObjectURL', {
      configurable: true,
      value: revokeObjectUrl,
    })
    const clickedDownloads: string[] = []
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(
      function (this: HTMLAnchorElement) {
        clickedDownloads.push(this.download)
      },
    )

    try {
      const client = new FakeAdminClient()
      renderDashboard(client)
      await screen.findByText('Recommended Track')

      const overview = screen.getByRole('region', { name: 'Обзор прослушиваний' })
      fireEvent.click(within(overview).getByRole('button', { name: 'Экспорт CSV' }))
      await waitFor(() => expect(client.downloadListeningExportCalls).toEqual([30]))
      await waitFor(() =>
        expect(clickedDownloads).toEqual(['listening-30d.csv']),
      )

      const recommendations = screen.getByRole('region', { name: 'Рекомендации' })
      fireEvent.click(within(recommendations).getByRole('button', { name: 'Экспорт CSV' }))
      await waitFor(() =>
        expect(client.downloadRecommendationExportCalls).toEqual([30]),
      )
      await waitFor(() =>
        expect(clickedDownloads).toEqual([
          'listening-30d.csv',
          'recommendations-30d.csv',
        ]),
      )
      expect(createObjectUrl).toHaveBeenCalledTimes(2)
      expect(revokeObjectUrl).toHaveBeenCalledTimes(2)
    } finally {
      if (originalCreate) {
        Object.defineProperty(URL, 'createObjectURL', originalCreate)
      } else {
        Reflect.deleteProperty(URL, 'createObjectURL')
      }
      if (originalRevoke) {
        Object.defineProperty(URL, 'revokeObjectURL', originalRevoke)
      } else {
        Reflect.deleteProperty(URL, 'revokeObjectURL')
      }
    }
  })

  it('shows an export error banner and re-enables the export button', async () => {
    const client = new FakeAdminClient()
    client.downloadListeningExportHandler = async () => {
      throw new ApiError(500, 'EXPORT_FAILED', 'Экспорт временно недоступен')
    }
    renderDashboard(client)

    const overview = await screen.findByRole('region', {
      name: 'Обзор прослушиваний',
    })
    fireEvent.click(within(overview).getByRole('button', { name: 'Экспорт CSV' }))

    expect(await screen.findByText('Экспорт временно недоступен')).toBeInTheDocument()
    expect(
      within(overview).getByRole('button', { name: 'Экспорт CSV' }),
    ).toBeEnabled()
  })

  it('filters and paginates listening events with a reset offset', async () => {
    const client = new FakeAdminClient()
    client.listeningEventsHandler = async (
      _days,
      limit,
      offset,
      eventType = '',
      _search = '',
    ) => {
      if (eventType) {
        return makeListeningEventPage(
          [
            makeListeningEvent(999, {
              title: 'Filtered Skip',
              username: 'alice',
              eventType: 'skip',
              listenPercent: 25,
              recommendationId: null,
            }),
          ],
          1,
          limit,
          offset,
        )
      }
      if (offset === 0) {
        return makeListeningEventPage(
          [
            makeListeningEvent(1, { title: 'Live Track A', username: 'alice' }),
            makeListeningEvent(2, {
              title: 'Live Track B',
              username: 'bob',
              eventType: 'skip',
              listenPercent: 45,
              recommendationId: null,
            }),
          ],
          3,
          limit,
          offset,
        )
      }
      if (offset === 2) {
        return makeListeningEventPage(
          [makeListeningEvent(3, { title: 'Live Track C', username: 'carol' })],
          3,
          limit,
          offset,
        )
      }
      throw new Error(`Unexpected events offset ${offset}`)
    }

    renderDashboard(client)
    expect(await screen.findByText('Live Track A')).toBeInTheDocument()

    const panel = screen
      .getByRole('heading', { name: 'События прослушивания' })
      .closest('article')
    expect(panel).not.toBeNull()
    expect(within(panel!).getByText('2 из 3')).toBeInTheDocument()
    expect(within(panel!).getAllByText('Пропуск').length).toBeGreaterThanOrEqual(1)
    expect(within(panel!).getByText('45%')).toBeInTheDocument()

    fireEvent.click(within(panel!).getByRole('button', { name: 'Показать ещё' }))
    expect(await within(panel!).findByText('Live Track C')).toBeInTheDocument()
    await waitFor(() => expect(client.listeningEventsCalls).toHaveLength(2))
    expect(client.listeningEventsCalls[1]).toMatchObject({
      days: 30,
      limit: 25,
      offset: 2,
      eventType: '',
      search: '',
    })

    fireEvent.change(within(panel!).getByLabelText('Тип события'), {
      target: { value: 'skip' },
    })
    expect(await within(panel!).findByText('Filtered Skip')).toBeInTheDocument()
    expect(within(panel!).getByText('1 из 1')).toBeInTheDocument()
    expect(client.listeningEventsCalls[2]).toMatchObject({
      days: 30,
      limit: 25,
      offset: 0,
      eventType: 'skip',
      search: '',
    })

    fireEvent.change(within(panel!).getByLabelText('Поиск'), {
      target: { value: 'alice' },
    })
    fireEvent.click(within(panel!).getByRole('button', { name: 'Найти' }))
    await waitFor(() =>
      expect(client.listeningEventsCalls[3]).toMatchObject({
        days: 30,
        limit: 25,
        offset: 0,
        eventType: 'skip',
        search: 'alice',
      }),
    )
  })

  it('validates, saves and resets recommendation settings', async () => {
    const client = new FakeAdminClient()
    client.updateRecommendationSettingsHandler = async (input) =>
      makeRecommendationSettings({
        ...input,
        updatedAt: '2027-01-02T09:00:00Z',
        updatedByUsername: 'admin2',
      })
    renderDashboard(client)

    const settingsRegion = await screen.findByRole('region', {
      name: 'Настройки рекомендаций',
    })
    const graphInput = await within(settingsRegion).findByLabelText('Graph discovery')
    const familiarInput = within(settingsRegion).getByLabelText('Familiar')
    const socialInput = within(settingsRegion).getByLabelText('Social')
    const explorationInput = within(settingsRegion).getByLabelText('Exploration')
    const saveButton = within(settingsRegion).getByRole('button', { name: 'Сохранить' })

    expect(graphInput).toHaveValue(4)
    expect(saveButton).toBeEnabled()

    fireEvent.change(graphInput, { target: { value: '0' } })
    fireEvent.change(familiarInput, { target: { value: '0' } })
    fireEvent.change(socialInput, { target: { value: '0' } })
    fireEvent.change(explorationInput, { target: { value: '1' } })

    expect(
      within(settingsRegion).getByText('Сумма весов должна быть больше 1.'),
    ).toBeInTheDocument()
    expect(saveButton).toBeDisabled()

    fireEvent.change(graphInput, { target: { value: '5' } })
    fireEvent.change(familiarInput, { target: { value: '3' } })
    fireEvent.change(socialInput, { target: { value: '2' } })
    fireEvent.change(explorationInput, { target: { value: '1' } })
    fireEvent.change(within(settingsRegion).getByLabelText('Decay lambda'), {
      target: { value: '0.5' },
    })
    fireEvent.change(
      within(settingsRegion).getByLabelText('Skip penalty multiplier'),
      { target: { value: '0.25' } },
    )
    expect(saveButton).toBeEnabled()

    fireEvent.click(saveButton)
    await waitFor(() =>
      expect(client.updateRecommendationSettingsCalls).toEqual([
        {
          graphDiscoveryWeight: 5,
          familiarWeight: 3,
          socialWeight: 2,
          explorationWeight: 1,
          decayLambda: 0.5,
          profileHorizonDays: 90,
          recentPlayedHours: 48,
          familiarUnplayedHours: 168,
          skipWindowMinutes: 15,
          skipPenaltyMultiplier: 0.25,
          coldStartMinPositive: 3,
          antiClumpWindow: 4,
        },
      ]),
    )
    expect(await screen.findByText('Настройки сохранены')).toBeInTheDocument()
    expect(
      within(settingsRegion).getByText(/02\.01\.2027 09:00 UTC/),
    ).toBeInTheDocument()
    expect(within(settingsRegion).getByText(/admin2/)).toBeInTheDocument()

    fireEvent.change(graphInput, { target: { value: '8' } })
    expect(screen.queryByText('Настройки сохранены')).not.toBeInTheDocument()
    fireEvent.click(within(settingsRegion).getByRole('button', { name: 'Сбросить' }))
    expect(graphInput).toHaveValue(5)

    fireEvent.change(graphInput, { target: { value: '101' } })
    expect(
      within(settingsRegion).getByText(
        'Graph discovery: укажите целое число от 0 до 100.',
      ),
    ).toBeInTheDocument()
    expect(saveButton).toBeDisabled()
  })

  it('refreshes every dashboard section from the header button', async () => {
    const client = new FakeAdminClient()
    renderDashboard(client)
    await screen.findByText('Recommended Track')
    await waitFor(() => expect(client.recommendationSettingsCalls).toBe(1))
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Обновить' })).toBeEnabled(),
    )

    fireEvent.click(screen.getByRole('button', { name: 'Обновить' }))

    await waitFor(() => expect(client.overviewCalls).toEqual([30, 30]))
    await waitFor(() =>
      expect(client.recommendationStatsCalls).toEqual([30, 30]),
    )
    await waitFor(() => expect(client.listeningEventsCalls).toHaveLength(2))
    await waitFor(() => expect(client.recommendationSettingsCalls).toBe(2))
    await waitFor(() =>
      expect(client.invitesCalls).toEqual([
        [20, 0],
        [20, 0],
      ]),
    )
  })

  it('renders the empty chart state', () => {
    render(<DailyActivityChart daily={[]} periodFrom="" periodTo="" />)
    expect(screen.getByText('Нет данных для графика')).toBeInTheDocument()
  })
})
