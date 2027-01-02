import { CheckCircle2, LoaderCircle, Save } from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
import { errorMessage } from '../api/client'
import type {
  AdminApi,
  RecommendationSettings,
  RecommendationSettingsInput,
} from '../api/types'
import { formatTimestamp } from '../lib/format'
import { ErrorBanner } from './ErrorBanner'

type SettingsField = keyof RecommendationSettingsInput

interface SettingsFieldDefinition {
  key: SettingsField
  label: string
  hint: string
  min: number
  max: number
  step: number
  integer: boolean
}

const BUCKET_FIELDS: SettingsFieldDefinition[] = [
  {
    key: 'graphDiscoveryWeight',
    label: 'Graph discovery',
    hint: 'Вес похожих треков',
    min: 0,
    max: 100,
    step: 1,
    integer: true,
  },
  {
    key: 'familiarWeight',
    label: 'Familiar',
    hint: 'Вес знакомых мотивов',
    min: 0,
    max: 100,
    step: 1,
    integer: true,
  },
  {
    key: 'socialWeight',
    label: 'Social',
    hint: 'Вес выбора слушателей',
    min: 0,
    max: 100,
    step: 1,
    integer: true,
  },
  {
    key: 'explorationWeight',
    label: 'Exploration',
    hint: 'Вес новых открытий',
    min: 0,
    max: 100,
    step: 1,
    integer: true,
  },
]

const SCORING_FIELDS: SettingsFieldDefinition[] = [
  {
    key: 'decayLambda',
    label: 'Decay lambda',
    hint: 'Затухание профиля, от 0 до 1',
    min: 0,
    max: 1,
    step: 0.001,
    integer: false,
  },
  {
    key: 'skipPenaltyMultiplier',
    label: 'Skip penalty multiplier',
    hint: 'Множитель штрафа за пропуск, от 0 до 1',
    min: 0,
    max: 1,
    step: 0.05,
    integer: false,
  },
  {
    key: 'coldStartMinPositive',
    label: 'Cold start min positive',
    hint: 'Минимум положительных сигналов для холодного старта',
    min: 0,
    max: 100,
    step: 1,
    integer: true,
  },
  {
    key: 'antiClumpWindow',
    label: 'Anti clump window',
    hint: 'Окно против повторов подряд',
    min: 0,
    max: 20,
    step: 1,
    integer: true,
  },
]

const WINDOW_FIELDS: SettingsFieldDefinition[] = [
  {
    key: 'profileHorizonDays',
    label: 'Profile horizon days',
    hint: 'Горизонт профиля, дней',
    min: 1,
    max: 365,
    step: 1,
    integer: true,
  },
  {
    key: 'recentPlayedHours',
    label: 'Recent played hours',
    hint: 'Недавно прослушанные треки, часов',
    min: 1,
    max: 720,
    step: 1,
    integer: true,
  },
  {
    key: 'familiarUnplayedHours',
    label: 'Familiar unplayed hours',
    hint: 'Знакомые непрослушанные треки, часов',
    min: 1,
    max: 2160,
    step: 1,
    integer: true,
  },
  {
    key: 'skipWindowMinutes',
    label: 'Skip window minutes',
    hint: 'Окно учёта пропусков, минут',
    min: 1,
    max: 1440,
    step: 1,
    integer: true,
  },
]

const ALL_FIELDS = [...BUCKET_FIELDS, ...SCORING_FIELDS, ...WINDOW_FIELDS]
const BUCKET_KEYS: SettingsField[] = BUCKET_FIELDS.map((field) => field.key)

type SettingsDraft = Record<SettingsField, string>

interface SettingsValidation {
  values: RecommendationSettingsInput | null
  fieldErrors: Partial<Record<SettingsField, string>>
  sumError: string | null
}

function settingsToDraft(settings: RecommendationSettings): SettingsDraft {
  const draft = {} as SettingsDraft
  for (const field of ALL_FIELDS) {
    draft[field.key] = String(settings[field.key])
  }
  return draft
}

function validateSettingsDraft(draft: SettingsDraft): SettingsValidation {
  const fieldErrors: Partial<Record<SettingsField, string>> = {}
  const parsed: Partial<Record<SettingsField, number>> = {}

  for (const field of ALL_FIELDS) {
    const raw = draft[field.key].trim()
    const value = raw === '' ? Number.NaN : Number(raw)
    const valid =
      Number.isFinite(value) &&
      (!field.integer || Number.isInteger(value)) &&
      value >= field.min &&
      value <= field.max
    if (!valid) {
      fieldErrors[field.key] = field.integer
        ? `${field.label}: укажите целое число от ${field.min} до ${field.max}.`
        : `${field.label}: укажите число от ${field.min} до ${field.max}.`
      continue
    }
    parsed[field.key] = value
  }

  let sumError: string | null = null
  const weightValues = BUCKET_KEYS.map((key) => parsed[key])
  if (weightValues.every((value): value is number => value !== undefined)) {
    const sum = weightValues.reduce((total, value) => total + value, 0)
    if (sum <= 1) sumError = 'Сумма весов должна быть больше 1.'
  }

  if (Object.keys(fieldErrors).length > 0 || sumError !== null) {
    return { values: null, fieldErrors, sumError }
  }

  return {
    values: {
      graphDiscoveryWeight: parsed.graphDiscoveryWeight!,
      familiarWeight: parsed.familiarWeight!,
      socialWeight: parsed.socialWeight!,
      explorationWeight: parsed.explorationWeight!,
      decayLambda: parsed.decayLambda!,
      profileHorizonDays: parsed.profileHorizonDays!,
      recentPlayedHours: parsed.recentPlayedHours!,
      familiarUnplayedHours: parsed.familiarUnplayedHours!,
      skipWindowMinutes: parsed.skipWindowMinutes!,
      skipPenaltyMultiplier: parsed.skipPenaltyMultiplier!,
      coldStartMinPositive: parsed.coldStartMinPositive!,
      antiClumpWindow: parsed.antiClumpWindow!,
    },
    fieldErrors,
    sumError,
  }
}

interface RecommendationSettingsSectionProps {
  client: AdminApi
  settings: RecommendationSettings | null
  isLoading: boolean
  error: string | null
  onRetry: () => void
  onSaved: (settings: RecommendationSettings) => void
}

export function RecommendationSettingsSection({
  client,
  settings,
  isLoading,
  error,
  onRetry,
  onSaved,
}: RecommendationSettingsSectionProps) {
  const [draft, setDraft] = useState<SettingsDraft | null>(null)
  const [isSaving, setIsSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)

  useEffect(() => {
    if (!settings) {
      setDraft(null)
      return
    }
    setDraft(settingsToDraft(settings))
    setSaveError(null)
  }, [settings])

  const validation = draft ? validateSettingsDraft(draft) : null
  const isValid = validation !== null && validation.values !== null
  const isDirty =
    settings !== null &&
    draft !== null &&
    ALL_FIELDS.some((field) => draft[field.key] !== String(settings[field.key]))

  function handleFieldChange(field: SettingsField, value: string) {
    setDraft((current) => (current ? { ...current, [field]: value } : current))
    setSaveError(null)
    setSaved(false)
  }

  function handleReset() {
    if (!settings) return
    setDraft(settingsToDraft(settings))
    setSaveError(null)
    setSaved(false)
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!validation?.values || isSaving) return

    const input = validation.values
    setIsSaving(true)
    setSaveError(null)
    setSaved(false)
    try {
      const updated = await client.updateRecommendationSettings(input)
      onSaved(updated)
      setDraft(settingsToDraft(updated))
      setSaved(true)
    } catch (caught) {
      setSaveError(errorMessage(caught, 'Не удалось сохранить настройки.'))
    } finally {
      setIsSaving(false)
    }
  }

  return (
    <section id="settings" className="section settings-section" aria-labelledby="settings-title">
      <div className="section-heading">
        <div>
          <span className="section-heading__eyebrow">Тонкая настройка</span>
          <h2 id="settings-title">Настройки рекомендаций</h2>
          <p>
            Веса источников, параметры скоринга и временные окна для управления качеством
            рекомендаций.
          </p>
        </div>
      </div>

      {error ? <ErrorBanner message={error} onRetry={onRetry} /> : null}

      {settings === null ? (
        !error && isLoading ? <SettingsSkeleton /> : null
      ) : draft && validation ? (
        <form className="panel settings-form" onSubmit={handleSubmit} noValidate>
          <fieldset className="settings-group">
            <legend>Веса источников</legend>
            <div className="settings-grid">
              {BUCKET_FIELDS.map((field) => (
                <SettingsInput
                  key={field.key}
                  field={field}
                  value={draft[field.key]}
                  error={validation.fieldErrors[field.key]}
                  disabled={isSaving}
                  onChange={handleFieldChange}
                />
              ))}
            </div>
            {validation.sumError ? (
              <p className="settings-sum-error">{validation.sumError}</p>
            ) : null}
          </fieldset>

          <fieldset className="settings-group">
            <legend>Скоринг</legend>
            <div className="settings-grid">
              {SCORING_FIELDS.map((field) => (
                <SettingsInput
                  key={field.key}
                  field={field}
                  value={draft[field.key]}
                  error={validation.fieldErrors[field.key]}
                  disabled={isSaving}
                  onChange={handleFieldChange}
                />
              ))}
            </div>
          </fieldset>

          <fieldset className="settings-group">
            <legend>Временные окна</legend>
            <div className="settings-grid">
              {WINDOW_FIELDS.map((field) => (
                <SettingsInput
                  key={field.key}
                  field={field}
                  value={draft[field.key]}
                  error={validation.fieldErrors[field.key]}
                  disabled={isSaving}
                  onChange={handleFieldChange}
                />
              ))}
            </div>
          </fieldset>

          {saveError ? <ErrorBanner message={saveError} /> : null}
          {saved ? (
            <div className="settings-success" role="status">
              <CheckCircle2 size={18} aria-hidden="true" />
              <span>Настройки сохранены</span>
            </div>
          ) : null}
          {!isValid ? (
            <div className="form-error" role="alert">
              Исправьте ошибки в настройках.
            </div>
          ) : null}

          <div className="settings-actions">
            <button
              type="submit"
              className="button button--primary"
              disabled={isSaving || !isValid}
            >
              {isSaving ? (
                <LoaderCircle className="spin" size={17} aria-hidden="true" />
              ) : (
                <Save size={17} aria-hidden="true" />
              )}
              {isSaving ? 'Сохраняем…' : 'Сохранить'}
            </button>
            <button
              type="button"
              className="button button--secondary"
              onClick={handleReset}
              disabled={isSaving || !isDirty}
            >
              Сбросить
            </button>
            <span className="settings-actions__meta">
              Обновлено: {formatTimestamp(settings.updatedAt)} ·{' '}
              {settings.updatedByUsername || '—'}
            </span>
          </div>
        </form>
      ) : null}
    </section>
  )
}

function SettingsInput({
  field,
  value,
  error,
  disabled,
  onChange,
}: {
  field: SettingsFieldDefinition
  value: string
  error: string | undefined
  disabled: boolean
  onChange: (field: SettingsField, value: string) => void
}) {
  const inputId = `settings-${field.key}`
  const hintId = `${inputId}-hint`
  const errorId = `${inputId}-error`
  const describedBy = error ? `${hintId} ${errorId}` : hintId

  return (
    <div className="settings-field">
      <label htmlFor={inputId}>{field.label}</label>
      <input
        id={inputId}
        name={field.key}
        type="number"
        min={field.min}
        max={field.max}
        step={field.step}
        value={value}
        disabled={disabled}
        aria-invalid={error ? true : undefined}
        aria-describedby={describedBy}
        onChange={(event) => onChange(field.key, event.target.value)}
      />
      <span id={hintId} className="settings-field__hint">
        {field.hint}
      </span>
      {error ? (
        <span id={errorId} className="settings-field__error">
          {error}
        </span>
      ) : null}
    </div>
  )
}

function SettingsSkeleton() {
  return (
    <div
      className="panel settings-form skeleton-panel"
      role="status"
      aria-label="Загрузка настроек рекомендаций"
    >
      <div className="skeleton skeleton--line skeleton--short" />
      <div className="skeleton skeleton--line" />
      <div className="skeleton skeleton--line" />
      <div className="skeleton skeleton--line" />
      <span className="sr-only">Загружаем настройки рекомендаций…</span>
    </div>
  )
}
