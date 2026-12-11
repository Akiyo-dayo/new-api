/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
/* eslint-disable react-refresh/only-export-components */
import { createContext, useContext } from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { toIntlLocale } from '@/i18n/languages'
import { formatTimestampToDate } from '@/lib/format'

import { formatRelativeTime, isTagAggregateRow } from '../lib'
import type { Channel, ChannelSuccessRate } from '../types'

export const CHANNEL_SUCCESS_RATE_WINDOWS = [
  { hours: 1, label: '1h' },
  { hours: 6, label: '6h' },
  { hours: 24, label: '24h' },
  { hours: 168, label: '7d' },
] as const

export type ChannelSuccessRateWindow =
  (typeof CHANNEL_SUCCESS_RATE_WINDOWS)[number]['hours']

const STORAGE_KEY = 'channels:success-rate-window'
const DEFAULT_WINDOW: ChannelSuccessRateWindow = 24

export function isChannelSuccessRateWindow(
  value: number
): value is ChannelSuccessRateWindow {
  return CHANNEL_SUCCESS_RATE_WINDOWS.some((item) => item.hours === value)
}

export function formatSuccessRateWindowLabel(hours: number): string {
  return (
    CHANNEL_SUCCESS_RATE_WINDOWS.find((item) => item.hours === hours)?.label ??
    `${hours}h`
  )
}

export function readStoredSuccessRateWindow(): ChannelSuccessRateWindow {
  try {
    const raw = Number(localStorage.getItem(STORAGE_KEY))
    if (isChannelSuccessRateWindow(raw)) {
      return raw
    }
  } catch {
    // Ignore storage unavailability (e.g. private mode).
  }
  return DEFAULT_WINDOW
}

export function writeStoredSuccessRateWindow(
  hours: ChannelSuccessRateWindow
): void {
  try {
    localStorage.setItem(STORAGE_KEY, String(hours))
  } catch {
    // Ignore storage unavailability.
  }
}

export type ChannelSuccessRateContextValue = {
  channels: Record<string, ChannelSuccessRate>
  windowHours: number
  errorLogEnabled: boolean
}

export const ChannelSuccessRateContext =
  createContext<ChannelSuccessRateContextValue>({
    channels: {},
    windowHours: DEFAULT_WINDOW,
    errorLogEnabled: true,
  })

export function useChannelSuccessRate(): ChannelSuccessRateContextValue {
  return useContext(ChannelSuccessRateContext)
}

/**
 * Resolves a channel row's success rate. Tag aggregate rows combine child
 * channels weighted by actual request count instead of averaging percentages.
 */
export function resolveChannelSuccessRate(
  channel: Channel,
  statsByChannel: Record<string, ChannelSuccessRate>
): ChannelSuccessRate | null {
  if (isTagAggregateRow(channel)) {
    let success = 0
    let errors = 0
    let lastSuccessAt = 0
    let lastErrorAt = 0
    for (const child of channel.children) {
      const stat = statsByChannel[String(child.id)]
      if (!stat) continue
      success += stat.success
      errors += stat.errors
      if (stat.last_success_at > lastSuccessAt) {
        lastSuccessAt = stat.last_success_at
      }
      if (stat.last_error_at > lastErrorAt) {
        lastErrorAt = stat.last_error_at
      }
    }
    const total = success + errors
    if (total <= 0) return null
    return {
      success,
      errors,
      success_rate: (success * 100) / total,
      last_success_at: lastSuccessAt,
      last_error_at: lastErrorAt,
    }
  }

  const stat = statsByChannel[String(channel.id)]
  if (!stat || stat.success + stat.errors <= 0) {
    return null
  }
  return stat
}

export function formatSuccessRate(rate: number, errors: number): string {
  if (errors <= 0) return '100%'
  if (rate <= 0) return '0%'
  // Never round up to 100% while at least one error exists in the window.
  if (rate >= 99.95) return '99.9%'
  return `${rate.toFixed(1)}%`
}

export function getSuccessRateVariant(rate: number): StatusVariant {
  if (rate >= 99) return 'success'
  if (rate >= 95) return 'light-green'
  if (rate >= 80) return 'warning'
  return 'danger'
}

export function ChannelSuccessRateHeader() {
  const { t } = useTranslation()
  const { windowHours } = useChannelSuccessRate()
  return (
    <span className='whitespace-nowrap'>
      {t('Success Rate')} ({formatSuccessRateWindowLabel(windowHours)})
    </span>
  )
}

export function ChannelSuccessRateCell({ channel }: { channel: Channel }) {
  const { t, i18n } = useTranslation()
  const { channels, windowHours, errorLogEnabled } = useChannelSuccessRate()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const stat = resolveChannelSuccessRate(channel, channels)
  const windowLabel = formatSuccessRateWindowLabel(windowHours)

  if (!errorLogEnabled) {
    return (
      <TooltipProvider>
        <Tooltip>
          <TooltipTrigger
            render={
              <span className='text-muted-foreground cursor-help text-xs tabular-nums'>
                -
              </span>
            }
          />
          <TooltipContent side='top'>
            <div className='max-w-xs space-y-1 text-xs'>
              <div>
                {t(
                  'Error logging is disabled; channel failure counts are not recorded.'
                )}
              </div>
              {stat && stat.success > 0 && (
                <div className='text-muted-foreground tabular-nums'>
                  {t('Success')} ({windowLabel}):{' '}
                  {stat.success.toLocaleString(locale)}
                </div>
              )}
            </div>
          </TooltipContent>
        </Tooltip>
      </TooltipProvider>
    )
  }

  if (!stat) {
    return <span className='text-muted-foreground text-xs'>-</span>
  }

  const total = stat.success + stat.errors
  const label = formatSuccessRate(stat.success_rate, stat.errors)
  const variant = getSuccessRateVariant(stat.success_rate)

  return (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger
          render={
            <StatusBadge
              label={label}
              variant={variant}
              size='sm'
              copyable={false}
              className='-ml-1.5 cursor-pointer tabular-nums'
            />
          }
        />
        <TooltipContent side='top'>
          <div className='space-y-1 text-xs tabular-nums'>
            <div className='font-medium'>
              {t('Success Rate')} ({windowLabel})
            </div>
            <div>
              {t('Success')}: {stat.success.toLocaleString(locale)}
            </div>
            <div>
              {t('Errors')}: {stat.errors.toLocaleString(locale)}
            </div>
            <div>
              {t('Total')}: {total.toLocaleString(locale)}
            </div>
            {stat.last_success_at > 0 && (
              <div className='text-muted-foreground'>
                {t('Last Success')}:{' '}
                {formatRelativeTime(stat.last_success_at, locale)} (
                {formatTimestampToDate(stat.last_success_at)})
              </div>
            )}
            {stat.last_error_at > 0 && (
              <div className='text-muted-foreground'>
                {t('Last Error')}:{' '}
                {formatRelativeTime(stat.last_error_at, locale)} (
                {formatTimestampToDate(stat.last_error_at)})
              </div>
            )}
          </div>
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
}
