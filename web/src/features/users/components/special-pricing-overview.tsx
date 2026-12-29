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
import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangle,
  CalendarClock,
  FileText,
  Flame,
  Pencil,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldAlert,
  Sparkles,
  Trash2,
  Users as UsersIcon,
  X,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { GroupBadge } from '@/components/group-badge'
import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { formatQuota } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import {
  SPECIAL_PRICING_OVERVIEW_QUERY_KEY,
  getSpecialPricingOverview,
  getUser,
  updateUser,
} from '../api'
import {
  DEFAULT_GROUP,
  ERROR_MESSAGES,
  USER_STATUS,
  USER_STATUSES,
} from '../constants'
import {
  formatOverrideExpiryTime,
  transformFormDataToPayload,
  transformUserToFormDefaults,
} from '../lib'
import type {
  SpecialPricingExtraGroup,
  SpecialPricingGroupRule,
  SpecialPricingModelRule,
  SpecialPricingRiskFlag,
  SpecialPricingUserItem,
} from '../types'
import { useUsers } from './users-provider'

export type SpecialPricingFilterKey =
  | 'all'
  | 'free_zero'
  | 'deep_discount'
  | 'above_public'
  | 'expired_or_expiring'
  | 'personal_override'
  | 'special_group'

// eslint-disable-next-line react-refresh/only-export-components
export function useSpecialPricingOverviewQuery() {
  const { t } = useTranslation()
  return useQuery({
    queryKey: SPECIAL_PRICING_OVERVIEW_QUERY_KEY,
    queryFn: async () => {
      const result = await getSpecialPricingOverview()
      if (!result.success || !result.data) {
        throw createServerError(
          result,
          t('Failed to load special pricing overview')
        )
      }
      return result.data
    },
    staleTime: 30 * 1000,
  })
}

function hasPersonalOverrideConfig(item: SpecialPricingUserItem): boolean {
  return (
    item.model_rules.length > 0 ||
    item.group_rules.some((rule) => rule.source === 'personal_override') ||
    item.extra_groups.some((entry) => entry.source === 'personal_override') ||
    item.is_expired ||
    item.is_expiring_soon ||
    Boolean(item.override_note?.trim()) ||
    Boolean(item.expires_at && item.expires_at > 0)
  )
}

function isExpiredOrExpiringItem(item: SpecialPricingUserItem): boolean {
  return (
    item.is_expired ||
    item.is_expiring_soon ||
    item.risk_flags.includes('expired') ||
    item.risk_flags.includes('expiring_soon')
  )
}

function formatDiscountRatioTag(
  discountRatio: number | null | undefined,
  language: string
): string | null {
  if (
    discountRatio == null ||
    !Number.isFinite(discountRatio) ||
    discountRatio <= 0
  ) {
    return null
  }
  if (Math.abs(discountRatio - 1) <= 0.0005) {
    return null
  }
  if (language.toLowerCase().startsWith('zh')) {
    return `${(discountRatio * 10).toFixed(1)}折`
  }
  return `${(discountRatio * 100).toFixed(1)}%`
}

function getRuleRiskChipClassName(
  riskFlags: SpecialPricingRiskFlag[],
  isInactiveExpired: boolean
): string {
  if (isInactiveExpired) {
    return 'border-amber-500/35 border-dashed bg-muted/50 text-muted-foreground'
  }
  if (riskFlags.includes('free_zero')) {
    return 'border-destructive/50 bg-destructive/10 text-destructive'
  }
  if (riskFlags.includes('deep_discount')) {
    return 'border-amber-500/50 bg-amber-500/10 text-amber-800 dark:text-amber-200'
  }
  if (riskFlags.includes('above_public')) {
    return 'border-sky-500/40 bg-sky-500/10 text-sky-800 dark:text-sky-200'
  }
  return 'border-border bg-background text-foreground'
}

function matchesSearchTerm(
  item: SpecialPricingUserItem,
  rawQuery: string
): boolean {
  const term = rawQuery.trim().toLowerCase()
  if (!term) return true

  const topLevelFields = [
    item.username,
    item.display_name,
    `#${item.user_id}`,
    String(item.user_id),
    item.group,
    item.override_note ?? '',
    item.remark ?? '',
  ]
  if (topLevelFields.some((field) => field.toLowerCase().includes(term))) {
    return true
  }
  if (
    item.group_rules.some((rule) =>
      rule.target_group.toLowerCase().includes(term)
    )
  ) {
    return true
  }
  if (
    item.model_rules.some(
      (rule) =>
        rule.model_name.toLowerCase().includes(term) ||
        (rule.expr && rule.expr.toLowerCase().includes(term))
    )
  ) {
    return true
  }
  if (
    item.extra_groups.some(
      (entry) =>
        entry.group.toLowerCase().includes(term) ||
        (entry.description && entry.description.toLowerCase().includes(term))
    )
  ) {
    return true
  }
  return false
}

function matchesQuickFilter(
  item: SpecialPricingUserItem,
  filter: SpecialPricingFilterKey
): boolean {
  switch (filter) {
    case 'all':
      return true
    case 'free_zero':
      return item.risk_flags.includes('free_zero')
    case 'deep_discount':
      return item.risk_flags.includes('deep_discount')
    case 'above_public':
      return item.risk_flags.includes('above_public')
    case 'expired_or_expiring':
      return isExpiredOrExpiringItem(item)
    case 'personal_override':
      return hasPersonalOverrideConfig(item)
    case 'special_group':
      return item.is_special_user_group
    default:
      return true
  }
}

type PendingMitigation =
  | { kind: 'clear_override'; item: SpecialPricingUserItem }
  | { kind: 'reset_group'; item: SpecialPricingUserItem }

export function SpecialPricingOverview() {
  const { t, i18n } = useTranslation()
  // Subscribe to currency store so formatQuota updates reactively when switched.
  useSystemConfigStore((state) => state.config.currency)

  const { setOpen, setCurrentRow, triggerRefresh, verificationActive } =
    useUsers()
  const { data, isLoading, isFetching, isError, error, refetch } =
    useSpecialPricingOverviewQuery()

  const [activeFilter, setActiveFilter] =
    useState<SpecialPricingFilterKey>('all')
  const [searchQuery, setSearchQuery] = useState('')
  const [loadingEditUserId, setLoadingEditUserId] = useState<number | null>(
    null
  )
  const [pendingMitigation, setPendingMitigation] =
    useState<PendingMitigation | null>(null)
  const [isMutating, setIsMutating] = useState(false)

  const summary = data?.summary
  const items = useMemo(() => data?.items ?? [], [data?.items])

  const filteredItems = useMemo(
    () =>
      items.filter(
        (item) =>
          matchesQuickFilter(item, activeFilter) &&
          matchesSearchTerm(item, searchQuery)
      ),
    [items, activeFilter, searchQuery]
  )

  const handleSelectCardFilter = (target: SpecialPricingFilterKey) => {
    setActiveFilter((prev) =>
      target !== 'all' && prev === target ? 'all' : target
    )
  }

  const handleEditUserConfig = async (item: SpecialPricingUserItem) => {
    setLoadingEditUserId(item.user_id)
    try {
      const result = await getUser(item.user_id)
      if (result.success && result.data) {
        setCurrentRow(result.data)
        setOpen('update')
      } else {
        handleServerError(result, t('Failed to load'))
      }
    } catch (err) {
      handleServerError(err, t('Failed to load'))
    } finally {
      setLoadingEditUserId((prev) => (prev === item.user_id ? null : prev))
    }
  }

  const handleConfirmMitigation = async () => {
    if (!pendingMitigation) return
    const { kind, item } = pendingMitigation
    setIsMutating(true)
    try {
      const userResult = await getUser(item.user_id)
      if (!userResult.success || !userResult.data) {
        handleServerError(userResult, t('Failed to load'))
        return
      }
      const freshUser = userResult.data
      const baseDefaults = transformUserToFormDefaults(freshUser)
      const nextFormValues =
        kind === 'clear_override'
          ? {
              ...baseDefaults,
              billing_override: {
                extra_usable_groups: [],
                group_ratios: {},
                model_overrides: {},
              },
            }
          : {
              ...baseDefaults,
              group: DEFAULT_GROUP,
            }

      const payload = transformFormDataToPayload(nextFormValues, freshUser.id)
      const updateResult = await updateUser(
        payload as typeof payload & { id: number }
      )
      if (updateResult.success) {
        toast.success(
          kind === 'clear_override'
            ? t('Personal billing overrides cleared')
            : t('User group reset to default')
        )
        setPendingMitigation(null)
        triggerRefresh(freshUser.id)
      } else {
        handleServerError(updateResult, t(ERROR_MESSAGES.UPDATE_FAILED))
      }
    } catch (err) {
      handleServerError(err, t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsMutating(false)
    }
  }

  const filterPills: { id: SpecialPricingFilterKey; label: string }[] = [
    { id: 'all', label: t('All') },
    { id: 'free_zero', label: t('Free / 0x Ratio') },
    { id: 'deep_discount', label: t('Deep Discount (<50%)') },
    { id: 'above_public', label: t('Above Public Price') },
    { id: 'expired_or_expiring', label: t('Due / Expired') },
    { id: 'personal_override', label: t('Personal Override') },
    { id: 'special_group', label: t('Special User Group') },
  ]

  const renderGroupRuleChip = (
    rule: SpecialPricingGroupRule,
    userExpired: boolean
  ) => {
    const isPersonal = rule.source === 'personal_override'
    const isInactive = isPersonal && userExpired
    const isFree = !isInactive && rule.effective_ratio === 0
    const discountTag = !isFree
      ? formatDiscountRatioTag(rule.discount_ratio, i18n.language)
      : null

    let prefixAndComparison: string
    if (rule.source === 'user_group') {
      prefixAndComparison = `${t('User Group')} ${rule.target_group}: ${rule.effective_ratio}x`
    } else if (rule.source === 'group_group_ratio') {
      prefixAndComparison = `${t('Group Exclusive')} ${rule.target_group}: ${t('Public')} ${rule.public_ratio}x → ${t('Group')} ${rule.effective_ratio}x`
    } else {
      prefixAndComparison = `${rule.target_group}: ${t('Public')} ${rule.public_ratio}x → ${t('Personal')} ${rule.effective_ratio}x`
    }

    return (
      <div
        key={`${rule.source}-${rule.target_group}`}
        className={cn(
          'inline-flex max-w-full flex-wrap items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium',
          getRuleRiskChipClassName(rule.risk_flags, isInactive)
        )}
      >
        <span className='font-mono break-all'>{prefixAndComparison}</span>
        {isFree && (
          <span className='font-semibold'>[{t('Free')}]</span>
        )}
        {discountTag && (
          <span className='font-mono opacity-90'>({discountTag})</span>
        )}
        {!rule.public_ratio_configured && (
          <span className='opacity-75'>[{t('Unconfigured ratio')}]</span>
        )}
        {isInactive && (
          <span className='opacity-80'>[{t('Inactive / Expired')}]</span>
        )}
      </div>
    )
  }

  const renderModelRuleChip = (
    rule: SpecialPricingModelRule,
    userExpired: boolean
  ) => {
    const isInactive = userExpired
    const isFree = !isInactive && rule.risk_flags.includes('free_zero')
    const discountTag = !isFree
      ? formatDiscountRatioTag(rule.discount_ratio, i18n.language)
      : null

    return (
      <div
        key={rule.model_name}
        className={cn(
          'inline-flex max-w-full flex-wrap items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs font-medium',
          getRuleRiskChipClassName(rule.risk_flags, isInactive)
        )}
      >
        <span className='font-mono font-semibold break-all'>
          {rule.model_name}:
        </span>
        <span className='font-mono'>
          {t('Public')} {rule.public_summary} → {t('Personal')}{' '}
          {rule.effective_summary}
        </span>
        {isFree && <span className='font-semibold'>[{t('Free')}]</span>}
        {discountTag && (
          <span className='font-mono font-semibold'>({discountTag})</span>
        )}
        {rule.mode === 'expr' && rule.expr && (
          <code className='bg-muted/70 rounded px-1 py-0.5 font-mono text-[11px] break-all'>
            {rule.expr}
          </code>
        )}
        {rule.ignore_group_ratio && (
          <span className='opacity-85'>[{t('Ignore group ratio')}]</span>
        )}
        {isInactive && (
          <span className='opacity-80'>[{t('Inactive / Expired')}]</span>
        )}
      </div>
    )
  }

  const renderExtraGroupChip = (
    entry: SpecialPricingExtraGroup,
    userExpired: boolean
  ) => {
    const isPersonal = entry.source === 'personal_override'
    const isInactive = isPersonal && userExpired
    const isRemoved = entry.action === 'remove'

    let extraChipToneClass =
      'border-emerald-500/35 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200'
    if (isInactive) {
      extraChipToneClass =
        'border-amber-500/35 border-dashed bg-muted/50 text-muted-foreground'
    } else if (isRemoved) {
      extraChipToneClass =
        'border-rose-500/35 bg-rose-500/10 text-rose-700 dark:text-rose-300'
    }

    return (
      <div
        key={`${entry.source}-${entry.action}-${entry.group}`}
        className={cn(
          'inline-flex max-w-full flex-wrap items-center gap-1 rounded-md border px-2 py-0.5 text-xs',
          extraChipToneClass
        )}
      >
        <span className='font-mono font-medium'>
          {isRemoved ? `- ${entry.group}` : `+ ${entry.group}`}
        </span>
        {!isPersonal && (
          <span className='text-[11px] opacity-75'>
            ({t('Group rule')})
          </span>
        )}
        {entry.description && (
          <span className='text-[11px] opacity-80'>· {entry.description}</span>
        )}
      </div>
    )
  }

  if (isLoading) {
    return (
      <div className='space-y-4'>
        <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4'>
          {[1, 2, 3, 4].map((idx) => (
            <Skeleton key={idx} className='h-24 w-full rounded-xl' />
          ))}
        </div>
        <Skeleton className='h-10 w-full rounded-lg' />
        <div className='space-y-3'>
          {[1, 2, 3].map((idx) => (
            <Skeleton key={idx} className='h-32 w-full rounded-xl' />
          ))}
        </div>
      </div>
    )
  }

  if (isError) {
    return (
      <div className='bg-card flex flex-col items-center justify-center gap-3 rounded-xl border p-8 text-center'>
        <ShieldAlert className='text-destructive size-8' />
        <div className='space-y-1'>
          <p className='text-sm font-semibold'>
            {t('Failed to load special pricing overview')}
          </p>
          {error instanceof Error && (
            <p className='text-muted-foreground text-xs'>{error.message}</p>
          )}
        </div>
        <Button
          type='button'
          variant='outline'
          size='sm'
          onClick={() => void refetch()}
        >
          <RefreshCw className='mr-1.5 size-3.5' />
          {t('Refresh')}
        </Button>
      </div>
    )
  }

  const totalSpecial = summary?.total_special_users ?? 0
  const personalCount = summary?.personal_override_users ?? 0
  const specialGroupCount = summary?.special_group_users ?? 0
  const freeZeroCount = summary?.free_zero_users ?? 0
  const deepDiscountCount = summary?.deep_discount_users ?? 0
  const expiredOrExpiringCount = summary?.expired_or_expiring_users ?? 0
  const totalUsedQuota = summary?.total_used_quota ?? 0

  return (
    <div className='space-y-4 pb-4'>
      {/* 1. 4 Clickable Summary Stat Cards */}
      <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4'>
        <button
          type='button'
          aria-pressed={activeFilter === 'all'}
          onClick={() => handleSelectCardFilter('all')}
          className={cn(
            'bg-card hover:bg-accent/40 flex flex-col justify-between rounded-xl border p-3.5 text-left transition-all',
            activeFilter === 'all' && 'ring-primary ring-2'
          )}
        >
          <div className='flex items-center justify-between gap-2'>
            <span className='text-muted-foreground text-xs font-medium'>
              {t('Special Pricing Users')}
            </span>
            <UsersIcon className='text-primary size-4 shrink-0' />
          </div>
          <div className='mt-2 text-2xl font-bold tabular-nums'>
            {totalSpecial}
          </div>
          <div className='text-muted-foreground mt-1 text-xs'>
            {t('Personal Override {{personal}} · Special Group {{group}}', {
              personal: personalCount,
              group: specialGroupCount,
            })}
          </div>
        </button>

        <button
          type='button'
          aria-pressed={activeFilter === 'free_zero'}
          onClick={() => handleSelectCardFilter('free_zero')}
          className={cn(
            'bg-card hover:bg-accent/40 flex flex-col justify-between rounded-xl border p-3.5 text-left transition-all',
            freeZeroCount > 0 && 'border-destructive/50 bg-destructive/5',
            activeFilter === 'free_zero' && 'ring-destructive ring-2'
          )}
        >
          <div className='flex items-center justify-between gap-2'>
            <span
              className={cn(
                'text-xs font-medium',
                freeZeroCount > 0
                  ? 'text-destructive'
                  : 'text-muted-foreground'
              )}
            >
              {t('Zero / Free High-Risk')}
            </span>
            <Flame
              className={cn(
                'size-4 shrink-0',
                freeZeroCount > 0
                  ? 'text-destructive'
                  : 'text-muted-foreground'
              )}
            />
          </div>
          <div
            className={cn(
              'mt-2 text-2xl font-bold tabular-nums',
              freeZeroCount > 0 && 'text-destructive'
            )}
          >
            {freeZeroCount}
          </div>
          <div className='text-muted-foreground mt-1 text-xs'>
            {t('0x ratio or $0 fixed price rules')}
          </div>
        </button>

        <button
          type='button'
          aria-pressed={activeFilter === 'deep_discount'}
          onClick={() => handleSelectCardFilter('deep_discount')}
          className={cn(
            'bg-card hover:bg-accent/40 flex flex-col justify-between rounded-xl border p-3.5 text-left transition-all',
            deepDiscountCount > 0 && 'border-amber-500/50 bg-amber-500/5',
            activeFilter === 'deep_discount' && 'ring-2 ring-amber-500'
          )}
        >
          <div className='flex items-center justify-between gap-2'>
            <span
              className={cn(
                'text-xs font-medium',
                deepDiscountCount > 0
                  ? 'text-amber-700 dark:text-amber-300'
                  : 'text-muted-foreground'
              )}
            >
              {t('Deep Discount (<50%) / Loss Alert')}
            </span>
            <AlertTriangle
              className={cn(
                'size-4 shrink-0',
                deepDiscountCount > 0
                  ? 'text-amber-600 dark:text-amber-400'
                  : 'text-muted-foreground'
              )}
            />
          </div>
          <div
            className={cn(
              'mt-2 text-2xl font-bold tabular-nums',
              deepDiscountCount > 0 && 'text-amber-700 dark:text-amber-300'
            )}
          >
            {deepDiscountCount}
          </div>
          <div className='text-muted-foreground mt-1 text-xs'>
            {t('Effective price < 50% of public price')}
          </div>
        </button>

        <button
          type='button'
          aria-pressed={activeFilter === 'expired_or_expiring'}
          onClick={() => handleSelectCardFilter('expired_or_expiring')}
          className={cn(
            'bg-card hover:bg-accent/40 flex flex-col justify-between rounded-xl border p-3.5 text-left transition-all',
            expiredOrExpiringCount > 0 && 'border-amber-500/40',
            activeFilter === 'expired_or_expiring' && 'ring-primary ring-2'
          )}
        >
          <div className='flex items-center justify-between gap-2'>
            <span className='text-muted-foreground text-xs font-medium'>
              {t('Expiring / Expired')}
            </span>
            <CalendarClock className='text-muted-foreground size-4 shrink-0' />
          </div>
          <div className='mt-2 text-2xl font-bold tabular-nums'>
            {expiredOrExpiringCount}
          </div>
          <div className='text-muted-foreground mt-1 text-xs tabular-nums'>
            {t('Total Special User Spend')}: {formatQuota(totalUsedQuota)}
          </div>
        </button>
      </div>

      {/* 2. Quick Filter Pills, Instant Search & Refresh */}
      <div className='bg-card flex flex-col gap-3 rounded-xl border p-3 lg:flex-row lg:items-center lg:justify-between'>
        <div className='flex flex-wrap items-center gap-1.5'>
          {filterPills.map((pill) => (
            <Button
              key={pill.id}
              type='button'
              size='xs'
              variant={activeFilter === pill.id ? 'default' : 'outline'}
              aria-pressed={activeFilter === pill.id}
              onClick={() => setActiveFilter(pill.id)}
            >
              {pill.label}
            </Button>
          ))}
        </div>

        <div className='flex items-center gap-2'>
          <div className='relative flex-1 lg:w-72'>
            <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2' />
            <Input
              value={searchQuery}
              onChange={(event) => setSearchQuery(event.target.value)}
              placeholder={t(
                'Search user, #ID, group, model, or risk memo...'
              )}
              aria-label={t('Search user, #ID, group, model, or risk memo...')}
              className='h-8 pr-7 pl-8 text-xs'
            />
            {searchQuery && (
              <button
                type='button'
                aria-label={t('Clear search')}
                onClick={() => setSearchQuery('')}
                className='text-muted-foreground hover:text-foreground absolute top-1/2 right-2 -translate-y-1/2 rounded p-0.5'
              >
                <X className='size-3.5' />
              </button>
            )}
          </div>
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void refetch()}
            disabled={isFetching}
            className='h-8 shrink-0 gap-1.5 text-xs'
          >
            <RefreshCw
              className={cn('size-3.5', isFetching && 'animate-spin')}
            />
            {t('Refresh')}
          </Button>
        </div>
      </div>

      {/* 3. Scannable Risk Ledger List */}
      {filteredItems.length === 0 ? (
        <div className='bg-card flex flex-col items-center justify-center gap-2 rounded-xl border py-12 text-center'>
          <Sparkles className='text-muted-foreground size-7' />
          <p className='text-sm font-medium'>
            {items.length === 0
              ? t('No special pricing or special group users found')
              : t('No matching special pricing users')}
          </p>
          <p className='text-muted-foreground text-xs'>
            {items.length === 0
              ? t(
                  'All users are currently on the default group with standard public pricing.'
                )
              : t('Try clearing the search query or switching filter pills.')}
          </p>
        </div>
      ) : (
        <div className='space-y-3'>
          {filteredItems.map((item) => {
            const hasPersonalOverride = hasPersonalOverrideConfig(item)
            const statusConfig =
              USER_STATUSES[item.status as keyof typeof USER_STATUSES]
            const isDisabled = item.status === USER_STATUS.DISABLED
            const hasFreeZero = item.risk_flags.includes('free_zero')
            const hasDeepDiscount = item.risk_flags.includes('deep_discount')
            const hasAbovePublic = item.risk_flags.includes('above_public')
            const isExpired =
              item.is_expired || item.risk_flags.includes('expired')
            const isExpiringSoon =
              !isExpired &&
              (item.is_expiring_soon ||
                item.risk_flags.includes('expiring_soon'))
            const formattedExpiry = formatOverrideExpiryTime(item.expires_at)

            let rowAccentBorderClass = 'border-l-primary/50'
            if (hasFreeZero) {
              rowAccentBorderClass = 'border-l-destructive'
            } else if (hasDeepDiscount || isExpired || isExpiringSoon) {
              rowAccentBorderClass = 'border-l-amber-500'
            }

            return (
              <div
                key={item.user_id}
                data-testid={`special-pricing-row-${item.user_id}`}
                className={cn(
                  'bg-card space-y-3 rounded-xl border border-l-4 p-3.5 transition-colors',
                  rowAccentBorderClass,
                  isDisabled && 'opacity-75'
                )}
              >
                {/* Row Top: Identity + Risk Badges + 1-Click Mitigation Actions */}
                <div className='flex flex-col gap-2.5 lg:flex-row lg:items-start lg:justify-between'>
                  <div className='min-w-0 flex-1 space-y-1.5'>
                    <div className='flex flex-wrap items-center gap-2'>
                      <span className='text-sm font-semibold'>
                        {item.display_name &&
                        item.display_name !== item.username
                          ? `${item.display_name} (@${item.username})`
                          : item.username}
                      </span>
                      <Badge
                        variant='outline'
                        className='font-mono text-[11px] tabular-nums'
                      >
                        #{item.user_id}
                      </Badge>
                      {statusConfig && (
                        <StatusBadge
                          label={t(statusConfig.labelKey)}
                          variant={statusConfig.variant}
                          copyable={false}
                        />
                      )}
                      <GroupBadge group={item.group} copyable={false} />

                      {hasFreeZero && (
                        <Badge variant='destructive'>
                          {t('Free / 0x Ratio')}
                        </Badge>
                      )}
                      {hasDeepDiscount && (
                        <Badge variant='warning'>{t('Deep Discount')}</Badge>
                      )}
                      {hasAbovePublic && (
                        <Badge
                          variant='outline'
                          className='border-sky-500/40 bg-sky-500/10 text-sky-700 dark:text-sky-300'
                        >
                          {t('Above Public')}
                        </Badge>
                      )}
                      {isExpired && (
                        <Badge
                          variant='outline'
                          className='border-amber-500/50 bg-amber-500/10 text-amber-800 dark:text-amber-300'
                        >
                          {t('Expired · Auto-reverted to Public Price')}
                        </Badge>
                      )}
                      {isExpiringSoon && (
                        <Badge variant='warning'>
                          {t('Expires within 72h')}
                        </Badge>
                      )}
                      {formattedExpiry && (
                        <span className='text-muted-foreground inline-flex items-center gap-1 font-mono text-xs'>
                          <CalendarClock className='size-3.5' />
                          {t('Expires at {{time}}', { time: formattedExpiry })}
                        </span>
                      )}
                    </div>

                    {/* Financial Impact */}
                    <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs'>
                      <span>
                        {t('Used Quota')}:{' '}
                        <strong className='text-foreground font-semibold tabular-nums'>
                          {formatQuota(item.used_quota)}
                        </strong>
                      </span>
                      <span>
                        {t('Remaining Quota')}:{' '}
                        <span className='text-foreground font-medium tabular-nums'>
                          {formatQuota(item.quota)}
                        </span>
                      </span>
                      <span>
                        {t('Requests')}:{' '}
                        <span className='text-foreground font-medium tabular-nums'>
                          {item.request_count.toLocaleString()}
                        </span>
                      </span>
                    </div>
                  </div>

                  {/* 1-Click Mitigation Actions */}
                  <div className='flex shrink-0 flex-wrap items-center gap-1.5'>
                    <Button
                      type='button'
                      variant='outline'
                      size='xs'
                      disabled={loadingEditUserId === item.user_id}
                      onClick={() => void handleEditUserConfig(item)}
                    >
                      <Pencil className='mr-1 size-3' />
                      {t('Edit Config')}
                    </Button>
                    {hasPersonalOverride && (
                      <Button
                        type='button'
                        variant='outline'
                        size='xs'
                        onClick={() =>
                          setPendingMitigation({
                            kind: 'clear_override',
                            item,
                          })
                        }
                        className='text-destructive hover:text-destructive border-destructive/30 hover:bg-destructive/10'
                      >
                        <Trash2 className='mr-1 size-3' />
                        {t('Clear Personal Overrides')}
                      </Button>
                    )}
                    {item.is_special_user_group && (
                      <Button
                        type='button'
                        variant='outline'
                        size='xs'
                        onClick={() =>
                          setPendingMitigation({
                            kind: 'reset_group',
                            item,
                          })
                        }
                      >
                        <RotateCcw className='mr-1 size-3' />
                        {t('Reset to Default Group')}
                      </Button>
                    )}
                  </div>
                </div>

                {/* Admin Memos (override_note & remark) */}
                {(item.override_note || item.remark) && (
                  <div className='bg-muted/40 flex flex-wrap items-center gap-x-4 gap-y-1 rounded-md px-2.5 py-1.5 text-xs'>
                    {item.override_note && (
                      <span className='inline-flex items-center gap-1.5 break-words'>
                        <FileText className='text-primary size-3.5 shrink-0' />
                        <span className='text-muted-foreground font-medium'>
                          {t('Risk Memo')}:
                        </span>
                        <span className='font-medium'>
                          {item.override_note}
                        </span>
                      </span>
                    )}
                    {item.remark && (
                      <span className='inline-flex items-center gap-1.5 break-words'>
                        <span className='text-muted-foreground font-medium'>
                          {t('User Remark')}:
                        </span>
                        <span>{item.remark}</span>
                      </span>
                    )}
                  </div>
                )}

                {/* All Effective Rules Inline */}
                <div className='space-y-2'>
                  {item.group_rules.length > 0 && (
                    <div className='flex flex-wrap items-center gap-1.5'>
                      {item.group_rules.map((rule) =>
                        renderGroupRuleChip(rule, isExpired)
                      )}
                    </div>
                  )}

                  {item.model_rules.length > 0 && (
                    <div className='flex flex-wrap items-center gap-1.5'>
                      {item.model_rules.map((rule) =>
                        renderModelRuleChip(rule, isExpired)
                      )}
                    </div>
                  )}

                  {item.extra_groups.length > 0 && (
                    <div className='flex flex-wrap items-center gap-1.5'>
                      {item.extra_groups.map((entry) =>
                        renderExtraGroupChip(entry, isExpired)
                      )}
                    </div>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      )}

      {/* Confirmation Dialog for 1-Click Mitigations */}
      <ConfirmDialog
        open={pendingMitigation !== null && !verificationActive}
        onOpenChange={(isOpen) => {
          if (!isOpen && !isMutating) {
            setPendingMitigation(null)
          }
        }}
        title={
          pendingMitigation?.kind === 'clear_override'
            ? t('Clear Personal Overrides')
            : t('Reset to Default Group')
        }
        desc={
          pendingMitigation?.kind === 'clear_override'
            ? t(
                'Clear all personal group ratios, model overrides, and extra hidden groups for {{username}}? Their user group and RPM limit will remain intact.',
                { username: pendingMitigation.item.username }
              )
            : t(
                'Reset {{username}} from group "{{group}}" back to "default"? Their personal billing overrides and RPM limit will be preserved.',
                {
                  username: pendingMitigation?.item.username ?? '',
                  group: pendingMitigation?.item.group ?? '',
                }
              )
        }
        confirmText={
          pendingMitigation?.kind === 'clear_override'
            ? t('Clear Personal Overrides')
            : t('Reset to Default Group')
        }
        destructive={pendingMitigation?.kind === 'clear_override'}
        isLoading={isMutating}
        handleConfirm={() => void handleConfirmMitigation()}
      />
    </div>
  )
}
