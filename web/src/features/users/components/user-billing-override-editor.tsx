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
  ChevronDown,
  Pencil,
  Plus,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { compileBillingExpression } from '@/features/pricing/lib/billing-expression/parser'
import { getCurrencyDisplay } from '@/lib/currency'
import { cn } from '@/lib/utils'

import { getAvailableOverrideModels } from '../api'
import {
  MAX_BILLING_OVERRIDE_NOTE_RUNES,
  capStringRunes,
  countBillingOverrideRules,
  datetimeLocalToUnixSeconds,
  formatOverrideExpiryTime,
  getBillingOverrideExpiryStatus,
  normalizeUserBillingOverride,
  unixSecondsToDatetimeLocal,
} from '../lib'
import {
  MAX_BILLING_OVERRIDE_VALUE,
  type UserBillingOverride,
  type UserModelBillingOverride,
  type UserModelOverrideMode,
} from '../types'

interface UserBillingOverrideEditorProps {
  value: UserBillingOverride | undefined
  onChange: (next: UserBillingOverride) => void
  groups: string[]
  userId?: number
  onDirtyDraftChange?: (hasPendingDraft: boolean) => void
  forceExpandSignal?: number
}

const MODEL_SPLIT_REGEX = /[,，\r\n]+/
const MAX_VISIBLE_MODEL_OPTIONS = 150
const MAX_VISIBLE_SELECTED_CHIPS = 40
const EXPIRY_PRESET_DAYS = [
  { days: 3, labelKey: '+3 Days' },
  { days: 7, labelKey: '+7 Days' },
  { days: 30, labelKey: '+30 Days' },
] as const

function compareAscii(a: string, b: string): number {
  if (a < b) return -1
  if (a > b) return 1
  return 0
}

function splitModelNames(raw: string): string[] {
  const seen = new Set<string>()
  const result: string[] = []
  for (const part of raw.split(MODEL_SPLIT_REGEX)) {
    const trimmed = part.trim()
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    result.push(trimmed)
  }
  return result
}

type OverrideNumberParseResult = {
  value: number | null
  hasError: boolean
}

function parseNonNegativeOverrideNumber(
  raw: string
): OverrideNumberParseResult {
  const trimmed = raw.trim()
  if (!trimmed) return { value: null, hasError: false }
  const num = Number(trimmed)
  if (!Number.isFinite(num) || num < 0 || num > MAX_BILLING_OVERRIDE_VALUE) {
    return { value: null, hasError: true }
  }
  return { value: num === 0 ? 0 : num, hasError: false }
}

export function UserBillingOverrideEditor({
  value,
  onChange,
  groups,
  userId,
  onDirtyDraftChange,
  forceExpandSignal,
}: UserBillingOverrideEditorProps) {
  const { t } = useTranslation()
  const { meta: currencyMeta } = getCurrencyDisplay()
  const currencyUnit =
    currencyMeta.kind === 'tokens' ? '$' : currencyMeta.symbol

  const normalized = useMemo(() => normalizeUserBillingOverride(value), [value])
  const counts = useMemo(
    () => countBillingOverrideRules(normalized),
    [normalized]
  )

  // Keep raw untrimmed note while typing so intermediate spaces are never stripped.
  const rawNote =
    typeof value?.note === 'string' ? capStringRunes(value.note) : ''
  const noteRuneCount = [...rawNote].length
  const expiryStatus = getBillingOverrideExpiryStatus(normalized.expires_at)
  const formattedExpiry = formatOverrideExpiryTime(normalized.expires_at)
  const hasAnyConfiguredState =
    counts.total > 0 ||
    Boolean(normalized.note) ||
    Boolean(normalized.expires_at)

  const [isOpen, setIsOpen] = useState(hasAnyConfiguredState)
  const userToggledRef = useRef(false)
  const previousUserIdRef = useRef<number | undefined>(userId)

  const groupRatioInputRef = useRef<HTMLInputElement>(null)
  const modelValueInputRef = useRef<HTMLInputElement>(null)
  const modelExprInputRef = useRef<HTMLInputElement>(null)

  // Section A state: group_ratios
  const [groupDraftName, setGroupDraftName] = useState('')
  const [groupDraftRatio, setGroupDraftRatio] = useState('')

  // Section B state: model_overrides
  const [modelSearch, setModelSearch] = useState('')
  const [selectedModels, setSelectedModels] = useState<string[]>([])
  const [showAllSelectedChips, setShowAllSelectedChips] = useState(false)
  const [modelMode, setModelMode] =
    useState<UserModelOverrideMode>('fixed_price')
  const [modelValueInput, setModelValueInput] = useState('')
  const [modelExprInput, setModelExprInput] = useState('')
  const [ignoreGroupRatio, setIgnoreGroupRatio] = useState(false)
  const [configuredModelFilter, setConfiguredModelFilter] = useState('')

  const buildNextOverride = (
    overrides?: Partial<UserBillingOverride>,
    options?: { clearExpiresAt?: boolean; nextNote?: string }
  ): UserBillingOverride => {
    const next: UserBillingOverride = {
      extra_usable_groups:
        overrides?.extra_usable_groups ?? normalized.extra_usable_groups,
      group_ratios: overrides?.group_ratios ?? normalized.group_ratios,
      model_overrides:
        overrides?.model_overrides ?? normalized.model_overrides,
    }
    const effectiveNote =
      options && 'nextNote' in options ? (options.nextNote ?? '') : rawNote
    if (effectiveNote.length > 0) {
      next.note = capStringRunes(effectiveNote)
    }
    if (!options?.clearExpiresAt) {
      const effectiveExpiresAt =
        overrides && 'expires_at' in overrides
           ? overrides.expires_at
          : normalized.expires_at
      if (
        typeof effectiveExpiresAt === 'number' &&
        Number.isFinite(effectiveExpiresAt) &&
        effectiveExpiresAt > 0
      ) {
        next.expires_at = Math.floor(effectiveExpiresAt)
      }
    }
    return next
  }

  const handleClearPendingDrafts = () => {
    setGroupDraftName('')
    setGroupDraftRatio('')
    setModelSearch('')
    setSelectedModels([])
    setShowAllSelectedChips(false)
    setModelValueInput('')
    setModelExprInput('')
    setIgnoreGroupRatio(false)
  }

  const handleClearOrphanedMeta = () => {
    userToggledRef.current = true
    onChange(
      buildNextOverride(undefined, { clearExpiresAt: true, nextNote: '' })
    )
  }

  const handleSwitchModelMode = (nextMode: UserModelOverrideMode) => {
    setModelMode(nextMode)
    if (nextMode === 'expr') {
      setModelValueInput('')
    } else {
      setModelExprInput('')
      setIgnoreGroupRatio(false)
    }
  }

  // Reset manual-toggle & draft states when switching target user; sync expansion when untouched.
  useEffect(() => {
    if (previousUserIdRef.current !== userId) {
      previousUserIdRef.current = userId
      userToggledRef.current = false
      setGroupDraftName('')
      setGroupDraftRatio('')
      setModelSearch('')
      setSelectedModels([])
      setShowAllSelectedChips(false)
      setModelMode('fixed_price')
      setModelValueInput('')
      setModelExprInput('')
      setIgnoreGroupRatio(false)
      setConfiguredModelFilter('')
      setIsOpen(hasAnyConfiguredState)
      return
    }
    if (!userToggledRef.current) {
      setIsOpen(hasAnyConfiguredState)
    }
  }, [userId, hasAnyConfiguredState])

  useEffect(() => {
    if (forceExpandSignal && forceExpandSignal > 0) {
      userToggledRef.current = true
      setIsOpen(true)
    }
  }, [forceExpandSignal])

  const hasPendingGroupDraft =
    groupDraftName.trim().length > 0 || groupDraftRatio.trim().length > 0
  const activeModelDraftValue =
    modelMode === 'expr' ? modelExprInput.trim() : modelValueInput.trim()
  const hasPendingModelDraft =
    selectedModels.length > 0 ||
    modelSearch.trim().length > 0 ||
    activeModelDraftValue.length > 0
  const hasOrphanedMeta =
    counts.total === 0 &&
    (rawNote.trim().length > 0 || Boolean(normalized.expires_at))
  const hasPendingInputDraft = hasPendingGroupDraft || hasPendingModelDraft
  const hasPendingDraft = hasPendingInputDraft || hasOrphanedMeta

  useEffect(() => {
    onDirtyDraftChange?.(hasPendingDraft)
  }, [hasPendingDraft, onDirtyDraftChange])

  const { data: availableModels = [] } = useQuery({
    queryKey: ['available-override-models'],
    queryFn: getAvailableOverrideModels,
    staleTime: 5 * 60 * 1000,
    enabled: isOpen,
  })

  const handleNoteChange = (nextRaw: string) => {
    userToggledRef.current = true
    onChange(
      buildNextOverride(undefined, { nextNote: capStringRunes(nextRaw) })
    )
  }

  const handleNoteBlur = () => {
    const trimmed = rawNote.trim()
    if (trimmed !== rawNote) {
      onChange(buildNextOverride(undefined, { nextNote: trimmed }))
    }
  }

  const handleSetPermanentExpiry = () => {
    userToggledRef.current = true
    onChange(buildNextOverride(undefined, { clearExpiresAt: true }))
  }

  const handleApplyExpiryPresetDays = (days: number) => {
    userToggledRef.current = true
    const targetUnix = Math.floor(Date.now() / 1000) + days * 86400
    onChange(buildNextOverride({ expires_at: targetUnix }))
  }

  const handleExpiresAtDatetimeChange = (rawDatetime: string) => {
    userToggledRef.current = true
    if (!rawDatetime.trim()) {
      onChange(buildNextOverride(undefined, { clearExpiresAt: true }))
      return
    }
    const unixSeconds = datetimeLocalToUnixSeconds(rawDatetime)
    if (unixSeconds !== undefined) {
      onChange(buildNextOverride({ expires_at: unixSeconds }))
    }
  }

  const groupOptions = useMemo(() => {
    const all = new Set<string>(groups)
    for (const key of Object.keys(normalized.group_ratios)) {
      all.add(key)
    }
    for (const key of normalized.extra_usable_groups) {
      all.add(key)
    }
    return [...all].sort().map((group) => ({ value: group, label: group }))
  }, [groups, normalized.extra_usable_groups, normalized.group_ratios])

  const groupRatioEntries = useMemo(
    () =>
      Object.entries(normalized.group_ratios).sort(([a], [b]) =>
        compareAscii(a, b)
      ),
    [normalized.group_ratios]
  )

  const parsedGroupRatioResult = parseNonNegativeOverrideNumber(groupDraftRatio)
  const parsedGroupRatio = parsedGroupRatioResult.value
  const canUpsertGroupRatio =
    groupDraftName.trim().length > 0 && parsedGroupRatio !== null

  const handleUpsertGroupRatio = () => {
    const targetGroup = groupDraftName.trim()
    if (parsedGroupRatio === null || !targetGroup) return
    userToggledRef.current = true
    onChange(
      buildNextOverride({
        group_ratios: {
          ...normalized.group_ratios,
          [targetGroup]: parsedGroupRatio,
        },
      })
    )
    setGroupDraftName('')
    setGroupDraftRatio('')
  }

  const handleRemoveGroupRatio = (groupName: string) => {
    userToggledRef.current = true
    const nextRatios = { ...normalized.group_ratios }
    delete nextRatios[groupName]
    onChange(
      buildNextOverride({
        group_ratios: nextRatios,
      })
    )
  }

  // Section B helpers
  const selectedModelSet = useMemo(
    () => new Set(selectedModels),
    [selectedModels]
  )

  const allCatalogModels = useMemo(() => {
    const set = new Set<string>(availableModels)
    for (const key of Object.keys(normalized.model_overrides)) {
      set.add(key)
    }
    return [...set].sort()
  }, [availableModels, normalized.model_overrides])

  const allCatalogModelSet = useMemo(
    () => new Set<string>(allCatalogModels),
    [allCatalogModels]
  )

  const filteredCatalogModels = useMemo(() => {
    const term = modelSearch.trim().toLowerCase()
    if (!term) return allCatalogModels
    return allCatalogModels.filter((name) => name.toLowerCase().includes(term))
  }, [allCatalogModels, modelSearch])

  const visibleCatalogModels = useMemo(
    () => filteredCatalogModels.slice(0, MAX_VISIBLE_MODEL_OPTIONS),
    [filteredCatalogModels]
  )

  const parsedCustomDraftModels = useMemo(
    () => splitModelNames(modelSearch),
    [modelSearch]
  )

  const hasNewCustomDraftModels = useMemo(
    () =>
      parsedCustomDraftModels.some(
        (item) => !selectedModelSet.has(item) && !allCatalogModelSet.has(item)
      ),
    [allCatalogModelSet, parsedCustomDraftModels, selectedModelSet]
  )

  const visibleSelectedModels = useMemo(
    () =>
      showAllSelectedChips
        ? selectedModels
        : selectedModels.slice(0, MAX_VISIBLE_SELECTED_CHIPS),
    [selectedModels, showAllSelectedChips]
  )
  const hiddenSelectedChipCount =
    selectedModels.length - visibleSelectedModels.length

  const toggleModelSelection = (modelName: string, checked: boolean) => {
    setSelectedModels((prev) => {
      if (checked) {
        return prev.includes(modelName) ? prev : [...prev, modelName]
      }
      return prev.filter((item) => item !== modelName)
    })
  }

  const handleAddCustomModels = () => {
    if (parsedCustomDraftModels.length === 0) return
    setSelectedModels((prev) => {
      const seen = new Set(prev)
      const added: string[] = []
      for (const name of parsedCustomDraftModels) {
        if (!seen.has(name)) {
          seen.add(name)
          added.push(name)
        }
      }
      return [...prev, ...added]
    })
    setModelSearch('')
  }

  const handleSelectFilteredModels = () => {
    if (filteredCatalogModels.length === 0) return
    setSelectedModels((prev) => {
      const seen = new Set(prev)
      const added: string[] = []
      for (const name of filteredCatalogModels) {
        if (!seen.has(name)) {
          seen.add(name)
          added.push(name)
        }
      }
      return [...prev, ...added]
    })
  }

  const targetModelsToApply =
    selectedModels.length > 0 ? selectedModels : parsedCustomDraftModels

  const parsedModelNumberResult =
    parseNonNegativeOverrideNumber(modelValueInput)
  const parsedModelNumericValue = parsedModelNumberResult.value
  const trimmedModelExpr = modelExprInput.trim()
  const exprCompilation = useMemo(
    () =>
      modelMode === 'expr' && trimmedModelExpr.length > 0
        ? compileBillingExpression(trimmedModelExpr)
        : null,
    [modelMode, trimmedModelExpr]
  )
  const exprValidationError = useMemo(() => {
    if (!exprCompilation) return null
    if (exprCompilation.status === 'invalid') {
      return exprCompilation.diagnostic.detail
    }
    if (
      exprCompilation.status === 'ready' &&
      exprCompilation.functions.has('u')
    ) {
      return t(
        'Task usage function u(...) is not supported in personal model overrides.'
      )
    }
    return null
  }, [exprCompilation, t])

  const isModelRuleValueValid =
    modelMode === 'expr'
      ? trimmedModelExpr.length > 0 && !exprValidationError
      : parsedModelNumericValue !== null

  const canApplyModelOverrides =
    targetModelsToApply.length > 0 && isModelRuleValueValid

  const handleApplyModelOverrides = () => {
    if (!canApplyModelOverrides) return

    let rule: UserModelBillingOverride
    if (modelMode === 'expr') {
      rule = {
        mode: 'expr',
        expr: trimmedModelExpr,
        ignore_group_ratio: ignoreGroupRatio,
      }
    } else {
      if (parsedModelNumericValue === null) return
      rule = {
        mode: modelMode,
        value: parsedModelNumericValue,
      }
    }

    const nextOverrides: Record<string, UserModelBillingOverride> = {
      ...normalized.model_overrides,
    }
    for (const modelName of targetModelsToApply) {
      const trimmed = modelName.trim()
      if (!trimmed) continue
      nextOverrides[trimmed] = { ...rule }
    }

    userToggledRef.current = true
    onChange(
      buildNextOverride({
        model_overrides: nextOverrides,
      })
    )
    setSelectedModels([])
    setShowAllSelectedChips(false)
    setModelSearch('')
    setModelValueInput('')
    setModelExprInput('')
    setIgnoreGroupRatio(false)
  }

  const handleEditModelOverride = (
    modelName: string,
    entry: UserModelBillingOverride
  ) => {
    setSelectedModels([modelName])
    setShowAllSelectedChips(false)
    setModelSearch('')
    setModelMode(entry.mode)
    if (entry.mode === 'expr') {
      setModelExprInput(entry.expr ?? '')
      setIgnoreGroupRatio(Boolean(entry.ignore_group_ratio))
      setModelValueInput('')
      requestAnimationFrame(() => {
        modelExprInputRef.current?.focus()
      })
    } else {
      setModelValueInput(entry.value !== undefined ? String(entry.value) : '')
      setModelExprInput('')
      setIgnoreGroupRatio(false)
      requestAnimationFrame(() => {
        modelValueInputRef.current?.focus()
      })
    }
  }

  const handleRemoveModelOverride = (modelName: string) => {
    userToggledRef.current = true
    const nextOverrides = { ...normalized.model_overrides }
    delete nextOverrides[modelName]
    onChange(
      buildNextOverride({
        model_overrides: nextOverrides,
      })
    )
  }

  const handleClearAllModelOverrides = () => {
    userToggledRef.current = true
    onChange(
      buildNextOverride({
        model_overrides: {},
      })
    )
  }

  const modelOverrideEntries = useMemo(
    () =>
      Object.entries(normalized.model_overrides).sort(([a], [b]) =>
        compareAscii(a, b)
      ),
    [normalized.model_overrides]
  )

  const filteredModelOverrideEntries = useMemo(() => {
    const term = configuredModelFilter.trim().toLowerCase()
    if (!term) return modelOverrideEntries
    return modelOverrideEntries.filter(([name, entry]) => {
      if (name.toLowerCase().includes(term)) return true
      if (entry.mode.toLowerCase().includes(term)) return true
      if (entry.expr && entry.expr.toLowerCase().includes(term)) return true
      return false
    })
  }, [configuredModelFilter, modelOverrideEntries])

  const formatModelRuleBadge = (entry: UserModelBillingOverride): string => {
    if (entry.mode === 'fixed_price') {
      return t('{{currency}}{{price}}/call', {
        currency: currencyUnit,
        price: String(entry.value ?? 0),
      })
    }
    if (entry.mode === 'multiplier') {
      return `×${entry.value ?? 0}`
    }
    return entry.expr ?? ''
  }

  const handleExtraGroupsChange = (nextGroups: string[]) => {
    userToggledRef.current = true
    const deduped = [
      ...new Set(nextGroups.map((g) => g.trim()).filter(Boolean)),
    ].sort()
    onChange(
      buildNextOverride({
        extra_usable_groups: deduped,
      })
    )
  }

  const getHeaderCountBadgeVariant = ():
    | 'default'
    | 'secondary'
    | 'outline' => {
    if (counts.total === 0) return 'secondary'
    if (expiryStatus === 'expired') return 'outline'
    return 'default'
  }

  const renderExpiryStatusBadge = () => {
    if (expiryStatus === 'permanent') {
      return (
        <Badge variant='secondary' className='text-[11px]'>
          {t('Permanent')}
        </Badge>
      )
    }
    if (expiryStatus === 'expired') {
      return (
        <Badge
          variant='outline'
          className='border-amber-500/50 bg-amber-500/10 text-[11px] text-amber-800 dark:text-amber-300'
        >
          {t(
            'Expired (billing has automatically reverted to default public pricing)'
          )}
        </Badge>
      )
    }
    if (expiryStatus === 'expiring_soon') {
      return (
        <Badge variant='warning' className='text-[11px]'>
          {t('Expiring soon')}
        </Badge>
      )
    }
    return (
      <Badge variant='outline' className='font-mono text-[11px]'>
        {t('Expires at {{time}}', { time: formattedExpiry })}
      </Badge>
    )
  }

  const getModelEntryBadgeVariant = (
    entry: UserModelBillingOverride
  ): 'destructive' | 'secondary' | 'outline' => {
    if (entry.mode !== 'expr' && entry.value === 0) return 'destructive'
    if (entry.mode === 'fixed_price') return 'secondary'
    return 'outline'
  }

  return (
    <Collapsible
      open={isOpen}
      onOpenChange={(nextOpen) => {
        userToggledRef.current = true
        setIsOpen(nextOpen)
      }}
      className='border-border/70 bg-muted/20 rounded-lg border'
    >
      <CollapsibleTrigger
        type='button'
        className='hover:bg-muted/40 flex w-full items-center justify-between gap-3 rounded-lg px-3.5 py-2.5 text-left transition-colors'
      >
        <div className='min-w-0 flex-1'>
          <div className='flex flex-wrap items-center gap-2'>
            <Sparkles className='text-primary size-4 shrink-0' />
            <span className='text-sm font-medium'>
              {t('Personal Billing & Group Overrides')}
            </span>
            <Badge
              variant={getHeaderCountBadgeVariant()}
              className={cn(
                'tabular-nums',
                counts.total > 0 &&
                  expiryStatus === 'expired' &&
                  'border-amber-500/40 bg-muted text-muted-foreground'
              )}
            >
              {counts.total > 0
                ? t('{{count}} active rules', { count: counts.total })
                : '0'}
            </Badge>
            {expiryStatus === 'expired' && (
              <Badge
                variant='outline'
                className='border-amber-500/50 bg-amber-500/10 text-amber-800 dark:text-amber-300'
              >
                {t('Billing Override · Expired')}
              </Badge>
            )}
            {expiryStatus === 'expiring_soon' && (
              <Badge variant='warning'>{t('Expiring soon')}</Badge>
            )}
          </div>
          <p className='text-muted-foreground mt-0.5 text-xs'>
            {t(
              'Configure per-user group ratios, model pricing overrides, and extra hidden groups.'
            )}
          </p>
        </div>
        <ChevronDown
          className={cn(
            'text-muted-foreground size-4 shrink-0 transition-transform duration-200',
            isOpen && 'rotate-180'
          )}
        />
      </CollapsibleTrigger>

      <CollapsibleContent
        onKeyDown={(event) => {
          // Defensive bubble guard: child input onKeyDown handlers fire first in React,
          // and no inner input (including MultiSelect/Combobox) can submit #user-form.
          if (
            event.key === 'Enter' &&
            !event.nativeEvent.isComposing &&
            event.target instanceof HTMLElement &&
            event.target.tagName !== 'BUTTON' &&
            event.target.tagName !== 'TEXTAREA'
          ) {
            event.preventDefault()
          }
        }}
        className='border-border/60 space-y-5 border-t px-3.5 py-3.5'
      >
        {expiryStatus === 'expired' && (
          <div
            role='alert'
            className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/50 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200'
          >
            <div className='flex items-center gap-2'>
              <AlertTriangle className='size-4 shrink-0 text-amber-600 dark:text-amber-400' />
              <span className='font-medium'>
                {t(
                  'Expired (billing has automatically reverted to default public pricing)'
                )}
              </span>
              {formattedExpiry && (
                <span className='font-mono opacity-80'>
                  ({formattedExpiry})
                </span>
              )}
            </div>
            <Button
              type='button'
              variant='ghost'
              size='xs'
              onClick={handleSetPermanentExpiry}
              className='h-6 px-2 text-amber-900 hover:text-amber-950 dark:text-amber-200'
            >
              {t('Permanent')}
            </Button>
          </div>
        )}

        {expiryStatus === 'expiring_soon' && (
          <div
            role='status'
            className='flex flex-wrap items-center gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200'
          >
            <CalendarClock className='size-4 shrink-0 text-amber-600 dark:text-amber-400' />
            <span className='font-medium'>{t('Expiring soon')}</span>
            {formattedExpiry && (
              <span className='font-mono'>
                {t('Expires at {{time}}', { time: formattedExpiry })}
              </span>
            )}
          </div>
        )}

        {hasPendingInputDraft && (
          <div
            role='status'
            className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300'
          >
            <span>
              {t(
                'Unapplied billing override draft — click Add / Apply to save it, or clear the draft.'
              )}
            </span>
            <Button
              type='button'
              variant='ghost'
              size='xs'
              onClick={handleClearPendingDrafts}
              className='h-6 px-2 text-amber-800 hover:text-amber-900 dark:text-amber-200'
            >
              {t('Clear draft')}
            </Button>
          </div>
        )}

        {hasOrphanedMeta && (
          <div
            role='status'
            className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300'
          >
            <span>
              {t(
                'Memo or expiration is set without any active override rules — add at least one rule, or clear memo & expiration.'
              )}
            </span>
            <Button
              type='button'
              variant='ghost'
              size='xs'
              onClick={handleClearOrphanedMeta}
              className='h-6 px-2 text-amber-800 hover:text-amber-900 dark:text-amber-200'
            >
              {t('Clear memo & expiration')}
            </Button>
          </div>
        )}

        {/* Governance Controls: Internal Risk Memo & Expiration */}
        <div className='bg-background/80 space-y-3 rounded-md border p-3'>
          <div className='space-y-1.5'>
            <div className='flex items-center justify-between gap-2'>
              <Label
                htmlFor='override-risk-memo'
                className='text-xs font-semibold'
              >
                {t('Internal Risk Memo (Admin Only)')}
              </Label>
              <span className='text-muted-foreground font-mono text-[11px] tabular-nums'>
                {noteRuneCount}/{MAX_BILLING_OVERRIDE_NOTE_RUNES}
              </span>
            </div>
            <Input
              id='override-risk-memo'
              value={rawNote}
              maxLength={MAX_BILLING_OVERRIDE_NOTE_RUNES}
              onChange={(event) => handleNoteChange(event.target.value)}
              onBlur={handleNoteBlur}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                  event.preventDefault()
                }
              }}
              placeholder={t(
                'e.g. Nero downstream partner price, cost floor $0.006 / contest approval'
              )}
              aria-label={t('Internal Risk Memo (Admin Only)')}
              className='text-xs'
            />
          </div>

          <div className='space-y-1.5'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <Label
                htmlFor='override-expires-at'
                className='text-xs font-semibold'
              >
                {t('Override Expiration')}
              </Label>
              {renderExpiryStatusBadge()}
            </div>

            <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
              <Input
                id='override-expires-at'
                type='datetime-local'
                value={unixSecondsToDatetimeLocal(normalized.expires_at)}
                onChange={(event) =>
                  handleExpiresAtDatetimeChange(event.target.value)
                }
                onKeyDown={(event) => {
                  if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                    event.preventDefault()
                  }
                }}
                aria-label={t('Override Expiration')}
                className='text-xs sm:w-52'
              />
              <div className='flex flex-wrap items-center gap-1.5'>
                <Button
                  type='button'
                  size='xs'
                  variant={expiryStatus === 'permanent' ? 'default' : 'outline'}
                  aria-pressed={expiryStatus === 'permanent'}
                  onClick={handleSetPermanentExpiry}
                >
                  {t('Permanent')}
                </Button>
                {EXPIRY_PRESET_DAYS.map((preset) => (
                  <Button
                    key={preset.days}
                    type='button'
                    size='xs'
                    variant='outline'
                    onClick={() => handleApplyExpiryPresetDays(preset.days)}
                  >
                    {t(preset.labelKey)}
                  </Button>
                ))}
              </div>
            </div>
          </div>
        </div>

        {/* Section A: Personal Group Ratios */}
        <div className='space-y-2.5'>
          <div className='flex items-center justify-between gap-2'>
            <div>
              <Label className='text-xs font-semibold'>
                {t('Personal Group Ratios')}
              </Label>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Override the ratio of specific groups for this user without changing global group settings.'
                )}
              </p>
            </div>
            {counts.groups > 0 && (
              <Badge variant='secondary' className='tabular-nums'>
                {counts.groups}
              </Badge>
            )}
          </div>

          <div className='flex flex-col gap-2 sm:flex-row'>
            <Combobox
              options={groupOptions}
              value={groupDraftName}
              onValueChange={(next) => setGroupDraftName(next ?? '')}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                  event.preventDefault()
                  if (canUpsertGroupRatio) {
                    handleUpsertGroupRatio()
                  }
                }
              }}
              allowCustomValue
              openOnFocus={false}
              placeholder={t('Select a group')}
              aria-label={t('Personal Group Ratios')}
              className='flex-1'
            />
            <Input
              ref={groupRatioInputRef}
              type='number'
              min='0'
              max='1000000'
              step='any'
              inputMode='decimal'
              value={groupDraftRatio}
              onChange={(event) => setGroupDraftRatio(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                  event.preventDefault()
                  handleUpsertGroupRatio()
                }
              }}
              placeholder={t('Group ratio (e.g. 0.27)')}
              aria-label={t('Group ratio (e.g. 0.27)')}
              aria-invalid={parsedGroupRatioResult.hasError}
              className='w-full sm:w-44'
            />
            <Button
              type='button'
              variant='secondary'
              onClick={handleUpsertGroupRatio}
              disabled={!canUpsertGroupRatio}
              className='shrink-0'
            >
              <Plus className='mr-1 size-3.5' />
              {t('Add / Update')}
            </Button>
          </div>

          {parsedGroupRatioResult.hasError && (
            <p role='alert' className='text-destructive text-xs'>
              {t('Enter a valid number between 0 and 1,000,000.')}
            </p>
          )}
          {parsedGroupRatio === 0 && (
            <p className='text-xs text-amber-700 dark:text-amber-300'>
              {t('0 means free / unbilled — confirm this is intentional.')}
            </p>
          )}

          {groupRatioEntries.length > 0 ? (
            <div className='bg-background divide-border/60 divide-y rounded-md border'>
              {groupRatioEntries.map(([groupName, ratio]) => (
                <div
                  key={groupName}
                  className='flex items-center justify-between gap-2 px-2.5 py-1.5 text-xs'
                >
                  <div className='flex min-w-0 items-center gap-2'>
                    <span className='truncate font-medium'>{groupName}</span>
                    <Badge
                      variant={ratio === 0 ? 'destructive' : 'outline'}
                      className='font-mono tabular-nums'
                    >
                      ×{ratio}
                    </Badge>
                  </div>
                  <div className='flex shrink-0 items-center gap-1'>
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon-xs'
                      aria-label={t('Edit {{name}}', { name: groupName })}
                      onClick={() => {
                        setGroupDraftName(groupName)
                        setGroupDraftRatio(String(ratio))
                        requestAnimationFrame(() => {
                          groupRatioInputRef.current?.focus()
                        })
                      }}
                    >
                      <Pencil className='size-3.5' />
                    </Button>
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon-xs'
                      aria-label={t('Remove {{name}}', { name: groupName })}
                      onClick={() => handleRemoveGroupRatio(groupName)}
                    >
                      <Trash2 className='text-destructive size-3.5' />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <p className='text-muted-foreground text-xs'>
              {t('No personal group ratios configured.')}
            </p>
          )}
        </div>

        {/* Section B: Personal Model Pricing & Multipliers */}
        <div className='border-border/60 space-y-3 border-t pt-4'>
          <div className='flex items-center justify-between gap-2'>
            <div>
              <Label className='text-xs font-semibold'>
                {t('Personal Model Pricing & Multipliers')}
              </Label>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Select one or multiple models at once, or enter custom model names separated by commas or newlines.'
                )}
              </p>
            </div>
            {counts.models > 0 && (
              <Badge variant='secondary' className='tabular-nums'>
                {counts.models}
              </Badge>
            )}
          </div>

          {/* Search & custom multi-model input */}
          <div className='space-y-2'>
            <div className='flex gap-2'>
              <Input
                value={modelSearch}
                onChange={(event) => setModelSearch(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key !== 'Enter' || event.nativeEvent.isComposing) {
                    return
                  }
                  event.preventDefault()
                  const trimmed = modelSearch.trim()
                  if (!trimmed) return
                  const isExactSingleMatch =
                    allCatalogModelSet.has(trimmed) ||
                    (filteredCatalogModels.length === 1 &&
                      filteredCatalogModels[0].toLowerCase() ===
                        trimmed.toLowerCase())
                  if (
                    MODEL_SPLIT_REGEX.test(modelSearch) ||
                    filteredCatalogModels.length === 0 ||
                    isExactSingleMatch
                  ) {
                    handleAddCustomModels()
                  }
                }}
                placeholder={t(
                  'Search models or enter custom names (comma/newline separated)...'
                )}
                aria-label={t(
                  'Search models or enter custom names (comma/newline separated)...'
                )}
                className='flex-1'
              />
              {(hasNewCustomDraftModels ||
                MODEL_SPLIT_REGEX.test(modelSearch)) && (
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  onClick={handleAddCustomModels}
                  className='shrink-0'
                >
                  <Plus className='mr-1 size-3.5' />
                  {t('Add custom models')}
                </Button>
              )}
            </div>

            {allCatalogModels.length > 0 && (
              <div className='bg-background rounded-md border'>
                <div className='border-border/60 flex items-center justify-between border-b px-2.5 py-1 text-xs'>
                  <span className='text-muted-foreground'>
                    {filteredCatalogModels.length} / {allCatalogModels.length}
                  </span>
                  {filteredCatalogModels.length > 0 && (
                    <Button
                      type='button'
                      variant='ghost'
                      size='xs'
                      onClick={handleSelectFilteredModels}
                    >
                      {t('Select filtered ({{count}})', {
                        count: filteredCatalogModels.length,
                      })}
                    </Button>
                  )}
                </div>
                {visibleCatalogModels.length > 0 ? (
                  <>
                    <div className='max-h-36 space-y-0.5 overflow-y-auto p-1.5'>
                      {visibleCatalogModels.map((modelName) => (
                        <label
                          key={modelName}
                          className='hover:bg-accent flex cursor-pointer items-center gap-2 rounded px-2 py-1 text-xs select-none'
                        >
                          <Checkbox
                            checked={selectedModelSet.has(modelName)}
                            onCheckedChange={(checked) =>
                              toggleModelSelection(modelName, Boolean(checked))
                            }
                          />
                          <span className='min-w-0 flex-1 truncate font-mono'>
                            {modelName}
                          </span>
                          {normalized.model_overrides[modelName] && (
                            <Badge
                              variant='outline'
                              className='shrink-0 font-mono text-[10px]'
                            >
                              {formatModelRuleBadge(
                                normalized.model_overrides[modelName]
                              )}
                            </Badge>
                          )}
                        </label>
                      ))}
                    </div>
                    {filteredCatalogModels.length >
                      MAX_VISIBLE_MODEL_OPTIONS && (
                      <div className='border-border/60 text-muted-foreground border-t px-2.5 py-1 text-[11px]'>
                        {t(
                          'Showing first {{visible}} of {{total}} models — search to narrow down.',
                          {
                            visible: MAX_VISIBLE_MODEL_OPTIONS,
                            total: filteredCatalogModels.length,
                          }
                        )}
                      </div>
                    )}
                  </>
                ) : (
                  <p className='text-muted-foreground px-2.5 py-2 text-xs'>
                    {t('No model found.')}
                  </p>
                )}
              </div>
            )}

            {selectedModels.length > 0 && (
              <div className='bg-background space-y-1.5 rounded-md border p-2'>
                <div className='flex items-center justify-between text-xs'>
                  <span className='font-medium'>
                    {t('Selected models ({{count}})', {
                      count: selectedModels.length,
                    })}
                  </span>
                  <Button
                    type='button'
                    variant='ghost'
                    size='xs'
                    onClick={() => {
                      setSelectedModels([])
                      setShowAllSelectedChips(false)
                    }}
                  >
                    {t('Clear selected models')}
                  </Button>
                </div>
                <div className='flex max-h-24 flex-wrap gap-1 overflow-y-auto'>
                  {visibleSelectedModels.map((modelName) => (
                    <Badge
                      key={modelName}
                      variant='secondary'
                      className='max-w-full gap-1 pr-1 font-mono text-xs'
                    >
                      <span className='max-w-full truncate sm:max-w-[14rem]'>
                        {modelName}
                      </span>
                      <button
                        type='button'
                        aria-label={t('Remove {{name}}', { name: modelName })}
                        onClick={() => toggleModelSelection(modelName, false)}
                        className='hover:bg-muted rounded-full p-0.5'
                      >
                        <X className='size-3' />
                      </button>
                    </Badge>
                  ))}
                  {hiddenSelectedChipCount > 0 && (
                    <Button
                      type='button'
                      variant='outline'
                      size='xs'
                      onClick={() => setShowAllSelectedChips(true)}
                      className='h-5 px-2 text-[11px]'
                    >
                      {t('+{{count}} more', { count: hiddenSelectedChipCount })}
                    </Button>
                  )}
                </div>
              </div>
            )}
          </div>

          {/* Mode selector & value editor */}
          <div className='bg-background space-y-2.5 rounded-md border p-2.5'>
            <div className='grid grid-cols-1 gap-1.5 sm:grid-cols-3'>
              <Button
                type='button'
                size='sm'
                variant={modelMode === 'fixed_price' ? 'default' : 'outline'}
                aria-pressed={modelMode === 'fixed_price'}
                onClick={() => handleSwitchModelMode('fixed_price')}
                className='h-auto min-w-0 py-1.5 text-center text-xs leading-tight whitespace-normal'
              >
                {t('Fixed net price per call')} ({currencyUnit})
              </Button>
              <Button
                type='button'
                size='sm'
                variant={modelMode === 'multiplier' ? 'default' : 'outline'}
                aria-pressed={modelMode === 'multiplier'}
                onClick={() => handleSwitchModelMode('multiplier')}
                className='h-auto min-w-0 py-1.5 text-center text-xs leading-tight whitespace-normal'
              >
                {t('Model price multiplier')} (×)
              </Button>
              <Button
                type='button'
                size='sm'
                variant={modelMode === 'expr' ? 'default' : 'outline'}
                aria-pressed={modelMode === 'expr'}
                onClick={() => handleSwitchModelMode('expr')}
                className='h-auto min-w-0 py-1.5 text-center text-xs leading-tight whitespace-normal'
              >
                {t('Custom billing expression')}
              </Button>
            </div>

            {modelMode === 'fixed_price' && (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Billed at a fixed net price per request ({{currency}}); group ratio is not multiplied again. Does not support OpenAI Realtime.',
                  { currency: currencyUnit }
                )}
              </p>
            )}
            {modelMode === 'multiplier' && (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Multiplied on top of the normal model price/ratio and the effective group ratio (e.g. 0.85 = 85%).'
                )}
              </p>
            )}
            {modelMode === 'expr' && (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Evaluated with tiered billing expression syntax; multiplies by effective group ratio unless ignored.'
                )}
              </p>
            )}

            {modelMode === 'expr' ? (
              <div className='space-y-2'>
                <Input
                  ref={modelExprInputRef}
                  value={modelExprInput}
                  onChange={(event) => setModelExprInput(event.target.value)}
                  onKeyDown={(event) => {
                    if (
                      event.key === 'Enter' &&
                      !event.nativeEvent.isComposing
                    ) {
                      event.preventDefault()
                      handleApplyModelOverrides()
                    }
                  }}
                  placeholder={t(
                    'Billing expression, e.g. tier("vip", p * 2 + c * 10)'
                  )}
                  aria-label={t('Custom billing expression')}
                  aria-invalid={Boolean(exprValidationError)}
                  className='font-mono text-xs'
                />
                {exprValidationError && (
                  <p role='alert' className='text-destructive text-xs'>
                    {t('Invalid expression: {{detail}}', {
                      detail: exprValidationError,
                    })}
                  </p>
                )}
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <label className='flex cursor-pointer items-center gap-2 text-xs select-none'>
                    <Checkbox
                      checked={ignoreGroupRatio}
                      onCheckedChange={(checked) =>
                        setIgnoreGroupRatio(Boolean(checked))
                      }
                    />
                    <span>{t('Ignore group ratio')}</span>
                  </label>
                  <Button
                    type='button'
                    size='sm'
                    onClick={handleApplyModelOverrides}
                    disabled={!canApplyModelOverrides}
                  >
                    <Plus className='mr-1 size-3.5' />
                    {targetModelsToApply.length > 0
                      ? t('Batch Add / Apply ({{count}})', {
                          count: targetModelsToApply.length,
                        })
                      : t('Batch Add / Apply')}
                  </Button>
                </div>
              </div>
            ) : (
              <div className='space-y-1.5'>
                <div className='flex flex-col gap-2 sm:flex-row'>
                  <Input
                    ref={modelValueInputRef}
                    type='number'
                    min='0'
                    max='1000000'
                    step='any'
                    inputMode='decimal'
                    value={modelValueInput}
                    onChange={(event) => setModelValueInput(event.target.value)}
                    onKeyDown={(event) => {
                      if (
                        event.key === 'Enter' &&
                        !event.nativeEvent.isComposing
                      ) {
                        event.preventDefault()
                        handleApplyModelOverrides()
                      }
                    }}
                    placeholder={
                      modelMode === 'fixed_price'
                        ? t('Net price per call (e.g. 0.008)')
                        : t('Multiplier (e.g. 0.85)')
                    }
                    aria-label={
                      modelMode === 'fixed_price'
                        ? t('Net price per call (e.g. 0.008)')
                        : t('Multiplier (e.g. 0.85)')
                    }
                    aria-invalid={parsedModelNumberResult.hasError}
                    className='flex-1'
                  />
                  <Button
                    type='button'
                    onClick={handleApplyModelOverrides}
                    disabled={!canApplyModelOverrides}
                    className='shrink-0'
                  >
                    <Plus className='mr-1 size-3.5' />
                    {targetModelsToApply.length > 0
                      ? t('Batch Add / Apply ({{count}})', {
                          count: targetModelsToApply.length,
                        })
                      : t('Batch Add / Apply')}
                  </Button>
                </div>
                {parsedModelNumberResult.hasError && (
                  <p role='alert' className='text-destructive text-xs'>
                    {t('Enter a valid number between 0 and 1,000,000.')}
                  </p>
                )}
                {parsedModelNumericValue === 0 && (
                  <p className='text-xs text-amber-700 dark:text-amber-300'>
                    {t(
                      '0 means free / unbilled — confirm this is intentional.'
                    )}
                  </p>
                )}
              </div>
            )}
          </div>

          {/* Configured model_overrides list */}
          {modelOverrideEntries.length > 0 ? (
            <div className='space-y-2'>
              <div className='flex items-center justify-between gap-2'>
                <span className='text-muted-foreground text-xs font-medium'>
                  {t('Configured Model Overrides ({{count}})', {
                    count: modelOverrideEntries.length,
                  })}
                </span>
                <Button
                  type='button'
                  variant='ghost'
                  size='xs'
                  onClick={handleClearAllModelOverrides}
                  className='text-destructive hover:text-destructive'
                >
                  {t('Clear all')}
                </Button>
              </div>

              {modelOverrideEntries.length > 5 && (
                <Input
                  value={configuredModelFilter}
                  onChange={(event) =>
                    setConfiguredModelFilter(event.target.value)
                  }
                  onKeyDown={(event) => {
                    if (
                      event.key === 'Enter' &&
                      !event.nativeEvent.isComposing
                    ) {
                      event.preventDefault()
                    }
                  }}
                  placeholder={t('Filter configured models...')}
                  aria-label={t('Filter configured models...')}
                  className='h-8 text-xs'
                />
              )}

              <div className='bg-background divide-border/60 max-h-56 divide-y overflow-y-auto rounded-md border'>
                {filteredModelOverrideEntries.map(([modelName, entry]) => (
                  <div
                    key={modelName}
                    className='flex items-center justify-between gap-2 px-2.5 py-1.5 text-xs'
                  >
                    <div className='flex min-w-0 flex-1 flex-wrap items-center gap-1.5'>
                      <span className='max-w-full truncate font-mono font-medium'>
                        {modelName}
                      </span>
                      <Badge
                        variant={getModelEntryBadgeVariant(entry)}
                        className='max-w-full truncate font-mono tabular-nums sm:max-w-[14rem]'
                      >
                        {formatModelRuleBadge(entry)}
                      </Badge>
                      {entry.mode === 'expr' && entry.ignore_group_ratio && (
                        <Badge variant='warning' className='text-[10px]'>
                          {t('Ignore group ratio')}
                        </Badge>
                      )}
                    </div>
                    <div className='flex shrink-0 items-center gap-1'>
                      <Button
                        type='button'
                        variant='ghost'
                        size='icon-xs'
                        aria-label={t('Edit {{name}}', { name: modelName })}
                        onClick={() =>
                          handleEditModelOverride(modelName, entry)
                        }
                      >
                        <Pencil className='size-3.5' />
                      </Button>
                      <Button
                        type='button'
                        variant='ghost'
                        size='icon-xs'
                        aria-label={t('Remove {{name}}', { name: modelName })}
                        onClick={() => handleRemoveModelOverride(modelName)}
                      >
                        <Trash2 className='text-destructive size-3.5' />
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            </div>
          ) : (
            <p className='text-muted-foreground text-xs'>
              {t('No personal model overrides configured.')}
            </p>
          )}
        </div>

        {/* Section C: Extra Usable Hidden Groups */}
        <div className='border-border/60 space-y-2 border-t pt-4'>
          <div className='flex items-center justify-between gap-2'>
            <div>
              <Label className='text-xs font-semibold'>
                {t('Extra Usable Hidden Groups')}
              </Label>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Grant this user access to hidden channel groups while keeping their primary group unchanged.'
                )}
              </p>
            </div>
            {counts.extraGroups > 0 && (
              <Badge variant='secondary' className='tabular-nums'>
                {counts.extraGroups}
              </Badge>
            )}
          </div>

          <MultiSelect
            options={groupOptions}
            selected={normalized.extra_usable_groups}
            onChange={handleExtraGroupsChange}
            allowCreate
            placeholder={t('Select or enter extra usable groups...')}
          />
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}
