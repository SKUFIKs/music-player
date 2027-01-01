import { Check, Copy, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

interface CopyButtonProps {
  text: string
  ariaLabel: string
  label?: string
  compact?: boolean
}

async function writeToClipboard(text: string): Promise<boolean> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Fall through to the legacy path for non-secure origins.
    }
  }

  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.setAttribute('readonly', '')
  textarea.style.position = 'fixed'
  textarea.style.opacity = '0'
  document.body.appendChild(textarea)
  textarea.select()
  try {
    return document.execCommand('copy')
  } catch {
    return false
  } finally {
    document.body.removeChild(textarea)
  }
}

export function CopyButton({ text, ariaLabel, label, compact = false }: CopyButtonProps) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'failed'>('idle')
  const timerRef = useRef<number | undefined>(undefined)

  useEffect(() => {
    return () => window.clearTimeout(timerRef.current)
  }, [])

  async function handleClick() {
    const ok = await writeToClipboard(text)
    setStatus(ok ? 'copied' : 'failed')
    window.clearTimeout(timerRef.current)
    timerRef.current = window.setTimeout(() => setStatus('idle'), 2200)
  }

  const description =
    status === 'copied' ? 'Скопировано' : status === 'failed' ? 'Не удалось скопировать' : ariaLabel
  const textLabel =
    status === 'copied' ? 'Скопировано' : status === 'failed' ? 'Ошибка копирования' : label

  return (
    <button
      type="button"
      className={
        compact
          ? `icon-button icon-button--success-${status}`
          : 'button button--secondary button--copy'
      }
      aria-label={description}
      title={compact ? description : undefined}
      onClick={handleClick}
    >
      {status === 'copied' ? (
        <Check size={compact ? 17 : 18} aria-hidden="true" />
      ) : status === 'failed' ? (
        <X size={compact ? 17 : 18} aria-hidden="true" />
      ) : (
        <Copy size={compact ? 17 : 18} aria-hidden="true" />
      )}
      {compact ? null : <span>{textLabel}</span>}
    </button>
  )
}
