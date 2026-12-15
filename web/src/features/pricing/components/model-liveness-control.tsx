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
import {
  Activity,
  ChevronDown,
  ChevronRight,
  Loader2,
  RefreshCw,
} from 'lucide-react'
import { memo, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { EXCLUDED_GROUPS, FILTER_ALL } from '../constants'
import type {
  ModelLivenessController,
  ModelLivenessEntry,
} from '../hooks/use-model-liveness'
import type {
  ModelLivenessChannelStatus,
  ModelLivenessResult,
  ModelLivenessStatus,
  PricingModel,
} from '../types'

function formatProbeLatency(ms?: number): string {
  if (!ms || !Number.isFinite(ms) || ms <= 0) return ''
  if (ms < 1000) return `${Math.round(ms)}ms`
  return `${(ms / 1000).toFixed(2)}s`
}

function formatProbeCost(quota?: number): string {
  if (quota == null || !Number.isFinite(quota) || quota <= 0) return ''
  return formatQuotaWithCurrency(quota, {
    digitsLarge: 2,
    digitsSmall: 6,
    abbreviate: false,
  })
}

function formatGroupRatio(ratio: number | undefined): string | undefined {
  if (ratio == null || !Number.isFinite(ratio)) return undefined
  const formatted = Number.isInteger(ratio)
    ? ratio.toString()
    : ratio.toFixed(3).replace(/0+$/, '').replace(/\.$/, '')
  return `x${formatted}`
}

function getUsableModelGroups(model: PricingModel): string[] {
  return (model.enable_groups || []).filter(
    (g) => Boolean(g) && !EXCLUDED_GROUPS.includes(g)
  )
}

function getStatusTone(status: ModelLivenessStatus) {
  switch (status) {
    case 'healthy':
      return {
        dot: 'bg-emerald-500',
        surface:
          'border-emerald-500/25 bg-emerald-500/8 text-emerald-700 hover:bg-emerald-500/12 dark:text-emerald-300',
        badge:
          'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
      }
    case 'degraded':
      return {
        dot: 'bg-amber-500',
        surface:
          'border-amber-500/30 bg-amber-500/10 text-amber-700 hover:bg-amber-500/15 dark:text-amber-300',
        badge: 'bg-amber-500/15 text-amber-700 dark:text-amber-300',
      }
    case 'unavailable':
      return {
        dot: 'bg-rose-500',
        surface:
          'border-rose-500/25 bg-rose-500/8 text-rose-700 hover:bg-rose-500/12 dark:text-rose-300',
        badge: 'bg-rose-500/15 text-rose-700 dark:text-rose-300',
      }
    case 'unsupported':
      return {
        dot: 'bg-muted-foreground/60',
        surface:
          'border-border/70 bg-muted/40 text-muted-foreground hover:bg-muted/60',
        badge: 'bg-muted text-muted-foreground',
      }
  }
}

function getChannelStatusText(
  status: ModelLivenessChannelStatus,
  t: ReturnType<typeof useTranslation>['t']
): string {
  if (status === 'healthy') return t('Available')
  if (status === 'unsupported') return t('Unsupported')
  return t('Model unavailable')
}

function resolveDirectGroup(
  selectedGroup: string | undefined,
  usableGroups: string[]
): string | undefined {
  if (
    selectedGroup &&
    selectedGroup !== FILTER_ALL &&
    usableGroups.includes(selectedGroup)
  ) {
    return selectedGroup
  }
  if (usableGroups.length === 1) {
    return usableGroups[0]
  }
  return undefined
}

function getChannelDotClass(status: ModelLivenessChannelStatus): string {
  switch (status) {
    case 'healthy':
      return 'bg-emerald-500'
    case 'unhealthy':
      return 'bg-rose-500'
    case 'unsupported':
      return 'bg-muted-foreground/60'
  }
}

function formatSummaryLabel(
  result: ModelLivenessResult,
  t: ReturnType<typeof useTranslation>['t']
): string {
  const minLatency = formatProbeLatency(result.min_latency_ms)
  if (result.status === 'unsupported') {
    return t('Live check not supported')
  }
  if (result.total_channels === 0) {
    return t('No enabled routes')
  }
  if (result.status === 'healthy') {
    return minLatency ? `${t('Available')} · ${minLatency}` : t('Available')
  }
  if (result.status === 'degraded') {
    const partial = t('Partially available ({{healthy}}/{{total}} routes)', {
      healthy: result.healthy_channels,
      total: result.tested_channels,
    })
    return minLatency ? `${partial} · ${minLatency}` : partial
  }
  if (result.total_channels > 1) {
    return `${t('Model unavailable')} · ${t('All {{total}} routes unavailable', { total: result.tested_channels })}`
  }
  const firstReason = result.channels[0]?.reason
  return firstReason
    ? `${t('Model unavailable')} · ${t(firstReason)}`
    : t('Model unavailable')
}

function formatBreakdownHeadline(
  result: ModelLivenessResult,
  t: ReturnType<typeof useTranslation>['t']
): string {
  if (result.status === 'unsupported') {
    return t('Live check not supported')
  }
  if (result.total_channels === 0) {
    return t('No enabled routes')
  }
  if (result.status === 'healthy') {
    return result.tested_channels > 1
      ? t('All {{total}} routes healthy', { total: result.tested_channels })
      : t('Route healthy')
  }
  if (result.status === 'degraded') {
    return t('{{healthy}} of {{total}} routes healthy', {
      healthy: result.healthy_channels,
      total: result.tested_channels,
    })
  }
  return result.tested_channels > 1
    ? t('All {{total}} routes unavailable', { total: result.tested_channels })
    : t('Route unavailable')
}

function formatCompactGroupBadge(
  entry: ModelLivenessEntry | undefined,
  t: ReturnType<typeof useTranslation>['t']
): { text: string; className: string } | null {
  if (!entry) return null
  if (entry.status === 'loading') {
    return {
      text: t('Checking...'),
      className: 'bg-muted text-muted-foreground',
    }
  }
  if (entry.status === 'error') {
    return {
      text: t('Failed'),
      className: 'bg-rose-500/15 text-rose-700 dark:text-rose-300',
    }
  }
  const result = entry.result
  if (!result) return null
  const tone = getStatusTone(result.status)
  if (result.status === 'unsupported') {
    return { text: t('Unsupported'), className: tone.badge }
  }
  if (result.total_channels === 0) {
    return { text: t('No routes'), className: tone.badge }
  }
  const latency = formatProbeLatency(result.min_latency_ms)
  if (result.status === 'healthy') {
    return {
      text: latency ? `${t('Available')} · ${latency}` : t('Available'),
      className: tone.badge,
    }
  }
  if (result.status === 'degraded') {
    return {
      text: latency
        ? `${t('Partially available')} · ${latency}`
        : t('Partially available'),
      className: tone.badge,
    }
  }
  return { text: t('Model unavailable'), className: tone.badge }
}

function ChannelBreakdownList(props: { result: ModelLivenessResult }) {
  const { t } = useTranslation()
  const { result } = props
  const minLatency = formatProbeLatency(result.min_latency_ms)
  const avgLatency = formatProbeLatency(result.avg_latency_ms)
  const totalCostText = formatProbeCost(result.total_quota)

  return (
    <div className='flex flex-col gap-2.5'>
      <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
        <div className='flex min-w-0 items-center gap-1.5'>
          <span
            className={cn(
              'size-2 shrink-0 rounded-full',
              getStatusTone(result.status).dot
            )}
          />
          <span className='truncate font-medium' title={result.group}>
            {result.group}
          </span>
        </div>
        <div className='text-muted-foreground flex shrink-0 items-center gap-1.5 text-[11px]'>
          <span>{formatBreakdownHeadline(result, t)}</span>
        </div>
      </div>

      {(result.healthy_channels > 0 || result.total_quota > 0) && (
        <div className='bg-muted/40 text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md px-2 py-1 font-mono text-[11px] tabular-nums'>
          {minLatency && (
            <span>
              {result.healthy_channels > 1
                ? t('Fastest {{latency}}', { latency: minLatency })
                : t('Latency {{latency}}', { latency: minLatency })}
            </span>
          )}
          {result.healthy_channels > 1 && avgLatency && (
            <span>
              {t('Avg {{latency}}', { latency: avgLatency })}
            </span>
          )}
          <span>
            {totalCostText
              ? t('Cost {{cost}}', { cost: totalCostText })
              : t('Cost Free')}
          </span>
        </div>
      )}

      {result.channels.length === 0 ? (
        <p className='text-muted-foreground text-xs'>
          {t('No enabled channels found for this model in the selected group.')}
        </p>
      ) : (
        <ul className='max-h-56 space-y-1.5 overflow-y-auto pr-0.5'>
          {result.channels.map((ch) => {
            const latency = formatProbeLatency(ch.latency_ms)
            const channelCost = formatProbeCost(ch.quota)
            const channelTitle = ch.channel_name
              ? `#${ch.channel_id} ${ch.channel_name}`
              : t('Route #{{index}}', { index: ch.index })
            const statusText = getChannelStatusText(ch.status, t)

            return (
              <li
                key={`${ch.index}-${ch.channel_id ?? 'anon'}`}
                className='border-border/60 bg-muted/20 flex flex-col gap-0.5 rounded-md border px-2 py-1.5 text-xs'
              >
                <div className='flex items-center justify-between gap-2'>
                  <span className='flex min-w-0 items-center gap-1.5 font-medium'>
                    <span
                      className={cn(
                        'size-1.5 shrink-0 rounded-full',
                        getChannelDotClass(ch.status)
                      )}
                    />
                    <span className='truncate' title={channelTitle}>
                      {channelTitle}
                    </span>
                  </span>
                  <span className='text-muted-foreground shrink-0 font-mono text-[11px] tabular-nums'>
                    {statusText}
                    {latency ? ` · ${latency}` : ''}
                    {channelCost ? ` · ${channelCost}` : ''}
                  </span>
                </div>
                {ch.reason && (
                  <p className='text-muted-foreground text-[11px] leading-snug break-words'>
                    {t(ch.reason)}
                  </p>
                )}
                {ch.detail && (
                  <p className='text-muted-foreground/80 font-mono text-[10px] leading-snug break-all'>
                    {ch.detail}
                  </p>
                )}
              </li>
            )
          })}
        </ul>
      )}

      {result.truncated && (
        <p className='text-muted-foreground text-[11px] leading-snug'>
          {t(
            'Tested top {{tested}} of {{total}} enabled channels by priority.',
            {
              tested: result.tested_channels,
              total: result.total_channels,
            }
          )}
        </p>
      )}
    </div>
  )
}

export interface ModelLivenessButtonProps {
  model: PricingModel
  selectedGroup?: string
  groupRatio?: Record<string, number>
  liveness: ModelLivenessController
}

export const ModelLivenessButton = memo(function ModelLivenessButton(
  props: ModelLivenessButtonProps
) {
  const { t } = useTranslation()
  const [pickerOpen, setPickerOpen] = useState(false)
  const user = useAuthStore((state) => state.auth.user)
  const usableGroups = useMemo(
    () => getUsableModelGroups(props.model),
    [props.model]
  )

  if (usableGroups.length === 0) {
    return null
  }

  const directGroup = resolveDirectGroup(props.selectedGroup, usableGroups)

  const modelName = props.model.model_name || ''

  if (directGroup) {
    const entry = props.liveness.getEntry(modelName, directGroup)
    const isLoading = entry?.status === 'loading'
    return (
      <Button
        type='button'
        variant='outline'
        size='sm'
        disabled={isLoading}
        aria-label={t('Live check')}
        title={
          user
            ? t('Test liveness for group {{group}}', { group: directGroup })
            : t('Please sign in to test model liveness')
        }
        className='h-7 shrink-0 gap-1 px-2 text-xs font-medium'
        onClick={(e) => {
          e.stopPropagation()
          if (!user) {
            toast.info(t('Please sign in to test model liveness'))
            return
          }
          void props.liveness.runTest(modelName, directGroup)
        }}
      >
        {isLoading ? (
          <Loader2 aria-hidden className='size-3 animate-spin' />
        ) : (
          <Activity aria-hidden className='size-3' />
        )}
        <span>{isLoading ? t('Checking') : t('Live check')}</span>
      </Button>
    )
  }

  const anyLoading = usableGroups.some(
    (g) => props.liveness.getEntry(modelName, g)?.status === 'loading'
  )

  return (
    <Popover open={pickerOpen} onOpenChange={setPickerOpen}>
      <PopoverTrigger
        render={
          <Button
            type='button'
            variant='outline'
            size='sm'
            aria-label={t('Live check')}
            title={
              user
                ? t('Select a group to test model liveness')
                : t('Please sign in to test model liveness')
            }
            className='h-7 shrink-0 gap-1 px-2 text-xs font-medium'
            onClick={(e) => {
              e.stopPropagation()
              if (!user) {
                e.preventDefault()
                toast.info(t('Please sign in to test model liveness'))
              }
            }}
          />
        }
      >
        {anyLoading ? (
          <Loader2 aria-hidden className='size-3 animate-spin' />
        ) : (
          <Activity aria-hidden className='size-3' />
        )}
        <span>{anyLoading ? t('Checking') : t('Live check')}</span>
        <ChevronDown aria-hidden className='size-3 opacity-60' />
      </PopoverTrigger>
      <PopoverContent
        align='end'
        className='w-80 p-3'
        onClick={(e) => e.stopPropagation()}
      >
        <div className='flex flex-col gap-2'>
          <div>
            <p className='text-xs font-semibold'>
              {t('Select group to test')}
            </p>
            <p
              className='text-muted-foreground truncate font-mono text-[11px]'
              title={modelName}
            >
              {modelName}
            </p>
            <p className='text-muted-foreground mt-1 text-[11px] leading-snug'>
              {t(
                'Billed from your account balance per succeeded channel and recorded in usage logs.'
              )}
            </p>
          </div>
          <div className='max-h-64 space-y-1 overflow-y-auto pr-0.5'>
            {usableGroups.map((group) => {
              const entry = props.liveness.getEntry(modelName, group)
              const isLoading = entry?.status === 'loading'
              const badge = formatCompactGroupBadge(entry, t)
              const ratioText = formatGroupRatio(
                props.groupRatio?.[group] ?? props.model.group_ratio?.[group]
              )
              let trailingContent: React.ReactNode
              if (isLoading) {
                trailingContent = (
                  <Loader2 className='text-muted-foreground size-3 animate-spin' />
                )
              } else if (badge) {
                trailingContent = (
                  <span
                    className={cn(
                      'rounded px-1.5 py-0.5 font-mono text-[10px] font-medium tabular-nums',
                      badge.className
                    )}
                  >
                    {badge.text}
                  </span>
                )
              } else {
                trailingContent = (
                  <span className='text-muted-foreground text-[11px]'>
                    {t('Test')}
                  </span>
                )
              }
              return (
                <button
                  key={group}
                  type='button'
                  disabled={isLoading}
                  onClick={() => {
                    if (!user) {
                      toast.info(t('Please sign in to test model liveness'))
                      return
                    }
                    setPickerOpen(false)
                    void props.liveness.runTest(modelName, group)
                  }}
                  className={cn(
                    'border-border/60 hover:bg-muted/60 flex w-full items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-left text-xs transition-colors',
                    isLoading && 'opacity-70'
                  )}
                >
                  <span className='flex min-w-0 items-center gap-1.5'>
                    <span className='truncate font-medium' title={group}>
                      {group}
                    </span>
                    {ratioText && (
                      <span className='bg-muted text-muted-foreground shrink-0 rounded px-1 py-0.5 font-mono text-[10px]'>
                        {ratioText}
                      </span>
                    )}
                  </span>
                  <span className='flex shrink-0 items-center gap-1'>
                    {trailingContent}
                  </span>
                </button>
              )
            })}
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
})

export interface ModelLivenessResultBarProps {
  model: PricingModel
  selectedGroup?: string
  liveness: ModelLivenessController
}

export const ModelLivenessResultBar = memo(function ModelLivenessResultBar(
  props: ModelLivenessResultBarProps
) {
  const { t } = useTranslation()
  const [detailsOpen, setDetailsOpen] = useState(false)
  const user = useAuthStore((state) => state.auth.user)
  const usableGroups = useMemo(
    () => getUsableModelGroups(props.model),
    [props.model]
  )
  const modelName = props.model.model_name || ''

  const hasSpecificGroupFilter = Boolean(
    props.selectedGroup && props.selectedGroup !== FILTER_ALL
  )

  const displayGroup = useMemo(() => {
    if (hasSpecificGroupFilter) {
      return props.selectedGroup
    }
    if (usableGroups.length === 1) {
      return usableGroups[0]
    }
    const last = props.liveness.getLastTestedGroup(modelName)
    if (last && usableGroups.includes(last)) {
      return last
    }
    return undefined
  }, [
    hasSpecificGroupFilter,
    props.selectedGroup,
    usableGroups,
    props.liveness,
    modelName,
  ])

  if (!displayGroup) {
    return null
  }

  const entry = props.liveness.getEntry(modelName, displayGroup)
  if (!entry) {
    return null
  }

  const showGroupPill = !hasSpecificGroupFilter && usableGroups.length > 1

  const handleRetest = (e: React.MouseEvent) => {
    e.stopPropagation()
    if (!user) {
      toast.info(t('Please sign in to test model liveness'))
      return
    }
    void props.liveness.runTest(modelName, displayGroup)
  }

  if (entry.status === 'loading' && !entry.result) {
    return (
      <div
        role='status'
        className='border-border/70 bg-muted/40 text-muted-foreground flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-xs'
      >
        <span className='flex min-w-0 items-center gap-1.5'>
          <Loader2 className='size-3 shrink-0 animate-spin' />
          {showGroupPill && (
            <span className='bg-background/70 max-w-28 truncate rounded px-1.5 py-0.5 text-[11px] font-medium'>
              {displayGroup}
            </span>
          )}
          <span className='truncate'>{t('Testing channel liveness...')}</span>
        </span>
      </div>
    )
  }

  if (entry.status === 'error' && !entry.result) {
    return (
      <div
        role='status'
        className='flex items-center justify-between gap-2 rounded-md border border-rose-500/25 bg-rose-500/8 px-2.5 py-1.5 text-xs text-rose-700 dark:text-rose-300'
      >
        <span className='flex min-w-0 items-center gap-1.5'>
          <span className='size-2 shrink-0 rounded-full bg-rose-500' />
          {showGroupPill && (
            <span className='bg-background/60 max-w-24 truncate rounded px-1 py-0.5 text-[11px] font-medium'>
              {displayGroup}
            </span>
          )}
          <span className='truncate' title={entry.error}>
            {entry.error || t('Liveness check failed')}
          </span>
        </span>
        <button
          type='button'
          aria-label={t('Re-test liveness')}
          onClick={handleRetest}
          className='hover:bg-background/50 shrink-0 rounded p-0.5 transition-colors'
        >
          <RefreshCw className='size-3' />
        </button>
      </div>
    )
  }

  const result = entry.result
  if (!result) return null
  const tone = getStatusTone(result.status)
  const summaryText = formatSummaryLabel(result, t)
  const isRetesting = entry.status === 'loading'

  return (
    <div
      role='status'
      className={cn(
        'flex items-center justify-between gap-1.5 rounded-md border px-2 py-1 text-xs transition-colors',
        tone.surface
      )}
    >
      <Popover open={detailsOpen} onOpenChange={setDetailsOpen}>
        <PopoverTrigger
          render={
            <button
              type='button'
              aria-label={t('View channel liveness details')}
              className='flex min-w-0 flex-1 items-center gap-1.5 text-left'
              onClick={(e) => e.stopPropagation()}
            />
          }
        >
          {isRetesting ? (
            <Loader2 className='size-3 shrink-0 animate-spin' />
          ) : (
            <span
              className={cn('size-2 shrink-0 rounded-full', tone.dot)}
            />
          )}
          {showGroupPill && (
            <span
              className='bg-background/60 max-w-20 shrink-0 truncate rounded px-1 py-0.5 text-[11px] font-medium'
              title={displayGroup}
            >
              {displayGroup}
            </span>
          )}
          <span
            className='truncate font-mono text-[11px] font-medium tabular-nums'
            title={summaryText}
          >
            {summaryText}
          </span>
          <ChevronRight aria-hidden className='ml-auto size-3 shrink-0 opacity-60' />
        </PopoverTrigger>
        <PopoverContent
          align='start'
          className='w-80 p-3'
          onClick={(e) => e.stopPropagation()}
        >
          <div className='flex flex-col gap-3'>
            <ChannelBreakdownList result={result} />
            <div className='border-border/60 flex items-center justify-between gap-2 border-t pt-2'>
              <span className='text-muted-foreground text-[11px]'>
                {t('Billed to your account and recorded in usage logs')}
              </span>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={isRetesting}
                className='h-7 gap-1 px-2 text-xs'
                onClick={handleRetest}
              >
                {isRetesting ? (
                  <Loader2 className='size-3 animate-spin' />
                ) : (
                  <RefreshCw className='size-3' />
                )}
                {t('Re-test')}
              </Button>
            </div>
          </div>
        </PopoverContent>
      </Popover>
      <button
        type='button'
        disabled={isRetesting}
        aria-label={t('Re-test liveness')}
        title={t('Re-test')}
        onClick={handleRetest}
        className='hover:bg-background/50 shrink-0 rounded p-0.5 transition-colors disabled:opacity-50'
      >
        <RefreshCw className={cn('size-3', isRetesting && 'animate-spin')} />
      </button>
    </div>
  )
})
