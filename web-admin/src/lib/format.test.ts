import { describe, expect, it } from 'vitest'
import {
  eventTypeLabel,
  formatMinutes,
  formatNumber,
  formatPercent,
  formatShortDate,
  formatTimestamp,
  inviteDurationLabel,
  inviteStatusLabel,
  periodLabel,
  plural,
  recommendationBucketLabel,
  recommendationProviderLabel,
} from './format'

describe('format helpers', () => {
  it('formats numbers and durations for the Russian interface', () => {
    expect(formatNumber(12345).replace(/\s/g, ' ')).toBe('12 345')
    expect(formatNumber(Number.NaN)).toBe('0')
    expect(formatMinutes(42.5)).toBe('43 мин')
    expect(formatMinutes(90)).toBe('1 ч 30 мин')
    expect(formatMinutes(-5)).toBe('0 мин')
    expect(formatMinutes(Number.NaN)).toBe('0 мин')
    expect(formatPercent(0.6)).toBe('60%')
    expect(formatPercent(Number.NaN)).toBe('0%')
  })

  it('formats UTC timestamps and short dates safely', () => {
    expect(formatTimestamp('2027-01-01T12:30:00Z')).toBe('01.01.2027 12:30 UTC')
    expect(formatTimestamp('')).toBe('—')
    expect(formatTimestamp('custom value')).toBe('custom value')
    expect(formatShortDate('2027-01-01T12:30:00Z')).toBe('01.01')
    expect(formatShortDate('')).toBe('—')
  })

  it('declines Russian nouns correctly', () => {
    expect(plural(1, 'трек', 'трека', 'треков')).toBe('1 трек')
    expect(plural(2, 'трек', 'трека', 'треков')).toBe('2 трека')
    expect(plural(5, 'трек', 'трека', 'треков')).toBe('5 треков')
    expect(plural(11, 'трек', 'трека', 'треков')).toBe('11 треков')
    expect(plural(21, 'трек', 'трека', 'треков')).toBe('21 трек')
  })

  it('maps period, duration and status labels', () => {
    expect(periodLabel(7)).toBe('7 дней')
    expect(periodLabel(30)).toBe('30 дней')
    expect(periodLabel(90)).toBe('90 дней')
    expect(periodLabel(14)).toBe('14 дней')
    expect(inviteDurationLabel(24)).toBe('24 часа')
    expect(inviteDurationLabel(72)).toBe('3 дня')
    expect(inviteDurationLabel(168)).toBe('7 дней')
    expect(inviteDurationLabel(720)).toBe('30 дней')
    expect(inviteDurationLabel(1)).toBe('1 ч')
    expect(inviteStatusLabel('active')).toBe('Активно')
    expect(inviteStatusLabel('used')).toBe('Использовано')
    expect(inviteStatusLabel('expired')).toBe('Истекло')
    expect(inviteStatusLabel('other')).toBe('other')
  })

  it('maps event types and falls back to the raw value', () => {
    expect(eventTypeLabel('play_complete')).toBe('Полное прослушивание')
    expect(eventTypeLabel('skip')).toBe('Пропуск')
    expect(eventTypeLabel('repeat')).toBe('Повтор')
    expect(eventTypeLabel('like')).toBe('Лайк')
    expect(eventTypeLabel('dislike')).toBe('Дизлайк')
    expect(eventTypeLabel('custom')).toBe('custom')
    expect(eventTypeLabel('')).toBe('Событие')
  })

  it('maps recommendation buckets and providers', () => {
    expect(recommendationBucketLabel('graph_discovery')).toBe('Похожие треки')
    expect(recommendationBucketLabel('familiar')).toBe('Знакомые мотивы')
    expect(recommendationBucketLabel('social')).toBe('Выбор слушателей')
    expect(recommendationBucketLabel('exploration')).toBe('Новые открытия')
    expect(recommendationBucketLabel('cold_start')).toBe('Старт подбора')
    expect(recommendationBucketLabel('custom')).toBe('custom')
    expect(recommendationBucketLabel('')).toBe('Рекомендации')

    expect(recommendationProviderLabel('yt_related')).toBe('YouTube Related')
    expect(recommendationProviderLabel('deezer')).toBe('Deezer')
    expect(recommendationProviderLabel('cooccurrence')).toBe('Co-occurrence')
    expect(recommendationProviderLabel('social')).toBe('Social')
    expect(recommendationProviderLabel('chart')).toBe('Chart')
    expect(recommendationProviderLabel('none')).toBe('Без провайдера')
    expect(recommendationProviderLabel('custom')).toBe('custom')
    expect(recommendationProviderLabel('')).toBe('Неизвестный провайдер')
  })
})
