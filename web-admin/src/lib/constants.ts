export const ADMIN_PERIOD_OPTIONS = [7, 30, 90] as const
export const ADMIN_INVITE_DURATION_OPTIONS = [24, 72, 168, 720] as const
export const INVITES_PAGE_SIZE = 20
export const LISTENING_EVENTS_PAGE_SIZE = 25
export const LISTENING_EVENT_TYPES = [
  'play_complete',
  'skip',
  'repeat',
  'like',
  'dislike',
  'add_to_playlist',
] as const
