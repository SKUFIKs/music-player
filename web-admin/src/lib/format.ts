const numberFormatter = new Intl.NumberFormat('ru-RU')

export function formatNumber(value: number): string {
  if (!Number.isFinite(value)) return '0'
  return numberFormatter.format(Math.max(0, Math.trunc(value)))
}

export function formatMinutes(minutes: number): string {
  const safeMinutes = Number.isFinite(minutes) && minutes > 0 ? minutes : 0
  const totalMinutes = Math.max(0, Math.round(safeMinutes))
  const hours = Math.floor(totalMinutes / 60)
  const remainingMinutes = totalMinutes % 60
  if (hours === 0) return `${remainingMinutes} мин`
  return `${hours} ч ${remainingMinutes} мин`
}

export function formatPercent(rate: number): string {
  const safeRate = Number.isFinite(rate) ? rate : 0
  return `${Math.round(safeRate * 100)}%`
}

export function formatTimestamp(raw: string): string {
  const value = raw.trim()
  if (!value) return '—'
  const match = /^(\d{4})-(\d{2})-(\d{2})[Tt ](\d{2}):(\d{2})/.exec(value)
  if (!match) return value
  const [, year, month, day, hour, minute] = match
  return `${day}.${month}.${year} ${hour}:${minute} UTC`
}

export function formatShortDate(raw: string): string {
  const value = raw.trim()
  const match = /^(\d{4})-(\d{2})-(\d{2})/.exec(value)
  if (!match) return value || '—'
  const [, , month, day] = match
  return `${day}.${month}`
}

export function formatDayLabel(date: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(date)
  if (!match) return date
  const [, year, month, day] = match
  return `${day}.${month}.${year}`
}

export function plural(
  count: number,
  one: string,
  few: string,
  many: string,
): string {
  const safe = Math.max(0, Math.trunc(count))
  const mod100 = safe % 100
  const mod10 = safe % 10
  if (mod100 >= 11 && mod100 <= 14) return `${safe} ${many}`
  if (mod10 === 1) return `${safe} ${one}`
  if (mod10 >= 2 && mod10 <= 4) return `${safe} ${few}`
  return `${safe} ${many}`
}

export function periodLabel(days: number): string {
  switch (days) {
    case 7:
      return '7 дней'
    case 30:
      return '30 дней'
    case 90:
      return '90 дней'
    default:
      return `${days} дней`
  }
}

export function inviteDurationLabel(hours: number): string {
  switch (hours) {
    case 24:
      return '24 часа'
    case 72:
      return '3 дня'
    case 168:
      return '7 дней'
    case 720:
      return '30 дней'
    default:
      return `${hours} ч`
  }
}

export function eventTypeLabel(eventType: string): string {
  switch (eventType) {
    case 'play_complete':
      return 'Полное прослушивание'
    case 'skip':
      return 'Пропуск'
    case 'repeat':
      return 'Повтор'
    case 'like':
      return 'Лайк'
    case 'dislike':
      return 'Дизлайк'
    case 'add_to_playlist':
      return 'Добавление в плейлист'
    default:
      return eventType || 'Событие'
  }
}

export function recommendationBucketLabel(bucket: string): string {
  switch (bucket) {
    case 'graph_discovery':
      return 'Похожие треки'
    case 'familiar':
      return 'Знакомые мотивы'
    case 'social':
      return 'Выбор слушателей'
    case 'exploration':
      return 'Новые открытия'
    case 'cold_start':
      return 'Старт подбора'
    default:
      return bucket || 'Рекомендации'
  }
}

export function recommendationProviderLabel(provider: string): string {
  switch (provider) {
    case 'yt_related':
      return 'YouTube Related'
    case 'deezer':
      return 'Deezer'
    case 'cooccurrence':
      return 'Co-occurrence'
    case 'social':
      return 'Social'
    case 'chart':
      return 'Chart'
    case 'none':
      return 'Без провайдера'
    default:
      return provider || 'Неизвестный провайдер'
  }
}

export function inviteStatusLabel(status: string): string {
  switch (status) {
    case 'active':
      return 'Активно'
    case 'used':
      return 'Использовано'
    case 'expired':
      return 'Истекло'
    default:
      return status || 'Неизвестно'
  }
}
