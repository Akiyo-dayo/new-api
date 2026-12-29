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
import { z } from 'zod'

import {
  type PermissionCatalog,
  type AdminPermissionMatrix,
  normalizeAdminPermissions,
} from '@/lib/admin-permissions'
import { quotaUnitsToDollars } from '@/lib/format'
import { ROLE } from '@/lib/roles'

import { DEFAULT_GROUP } from '../constants'
import {
  MAX_BILLING_OVERRIDE_VALUE,
  userBillingOverrideSchema,
  type User,
  type UserBillingOverride,
  type UserFormData,
  type UserModelBillingOverride,
} from '../types'

// ============================================================================
// Form Schema
// ============================================================================

/** Mirrors setting.MaxModelRequestRPM on the backend. */
const MAX_USER_RPM = 1_000_000

export const userFormSchema = z.object({
  username: z.string().min(1, 'Username is required'),
  display_name: z.string().optional(),
  password: z.string().optional(),
  role: z.number().optional(),
  quota_dollars: z.number().min(0).optional(),
  group: z.string().optional(),
  remark: z.string().optional(),
  // Empty = follow the group / default RPM; otherwise a whole number, 0 = unlimited.
  rpm_limit: z
    .string()
    .trim()
    .refine(
      (value) =>
        value === '' || (/^\d+$/.test(value) && Number(value) <= MAX_USER_RPM),
      'Enter a whole number between 0 and 1,000,000, or leave empty'
    )
    .optional(),
  billing_override: userBillingOverrideSchema.optional(),
  admin_permissions: z
    .record(z.string(), z.record(z.string(), z.boolean()))
    .optional(),
})

/** Reads the admin-owned per-user RPM out of the user's settings JSON. */
export function readUserRPMLimit(setting: string | undefined): string {
  if (!setting) return ''
  try {
    const parsed: unknown = JSON.parse(setting)
    if (typeof parsed !== 'object' || parsed === null) return ''
    const rpm = (parsed as { rpm_limit?: unknown }).rpm_limit
    return typeof rpm === 'number' ? String(rpm) : ''
  } catch {
    return ''
  }
}

export const MAX_BILLING_OVERRIDE_NOTE_RUNES = 255
export const EXPIRING_SOON_WINDOW_SECONDS = 72 * 3600

export type BillingOverrideExpiryStatus =
  | 'permanent'
  | 'active'
  | 'expiring_soon'
  | 'expired'

export interface NormalizedUserBillingOverride {
  note?: string
  expires_at?: number
  extra_usable_groups: string[]
  group_ratios: Record<string, number>
  model_overrides: Record<string, UserModelBillingOverride>
}

export interface UserBillingOverrideCounts {
  total: number
  groups: number
  extraGroups: number
  models: number
}

/** Caps a string at `maxRunes` Unicode code points (matching Go rune counting). */
export function capStringRunes(
  raw: string,
  maxRunes = MAX_BILLING_OVERRIDE_NOTE_RUNES
): string {
  const runes = [...raw]
  return runes.length > maxRunes ? runes.slice(0, maxRunes).join('') : raw
}

/** Evaluates expiration lifecycle status of a billing override timestamp. */
export function getBillingOverrideExpiryStatus(
  expiresAt: number | undefined,
  nowUnixSeconds = Math.floor(Date.now() / 1000)
): BillingOverrideExpiryStatus {
  if (
    typeof expiresAt !== 'number' ||
    !Number.isFinite(expiresAt) ||
    expiresAt <= 0
  ) {
    return 'permanent'
  }
  const normalizedTs = Math.floor(expiresAt)
  if (normalizedTs <= nowUnixSeconds) {
    return 'expired'
  }
  if (normalizedTs - nowUnixSeconds <= EXPIRING_SOON_WINDOW_SECONDS) {
    return 'expiring_soon'
  }
  return 'active'
}

/** Formats a Unix timestamp (seconds) as local `YYYY-MM-DDTHH:mm` for `<input type="datetime-local">`. */
export function unixSecondsToDatetimeLocal(
  unixSeconds: number | undefined
): string {
  if (
    typeof unixSeconds !== 'number' ||
    !Number.isFinite(unixSeconds) ||
    unixSeconds <= 0
  ) {
    return ''
  }
  const date = new Date(Math.floor(unixSeconds) * 1000)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

/** Parses a `<input type="datetime-local">` value into Unix seconds, or `undefined` if empty/invalid. */
export function datetimeLocalToUnixSeconds(raw: string): number | undefined {
  const trimmed = raw.trim()
  if (!trimmed) return undefined
  const ms = new Date(trimmed).getTime()
  if (!Number.isFinite(ms) || ms <= 0) return undefined
  return Math.floor(ms / 1000)
}

/** Formats a Unix timestamp (seconds) as `YYYY-MM-DD HH:mm` in local time for display. */
export function formatOverrideExpiryTime(
  unixSeconds: number | undefined
): string {
  if (
    typeof unixSeconds !== 'number' ||
    !Number.isFinite(unixSeconds) ||
    unixSeconds <= 0
  ) {
    return ''
  }
  const date = new Date(Math.floor(unixSeconds) * 1000)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

/** Normalizes a UserBillingOverride into trimmed, deduplicated collections. */
export function normalizeUserBillingOverride(
  override: UserBillingOverride | undefined
): NormalizedUserBillingOverride {
  const extraSet = new Set<string>()
  if (Array.isArray(override?.extra_usable_groups)) {
    for (const raw of override.extra_usable_groups) {
      if (typeof raw !== 'string') continue
      const trimmed = raw.trim()
      if (trimmed) extraSet.add(trimmed)
    }
  }
  const extra_usable_groups = [...extraSet].sort()

  const group_ratios: Record<string, number> = {}
  if (
    override?.group_ratios &&
    typeof override.group_ratios === 'object' &&
    !Array.isArray(override.group_ratios)
  ) {
    for (const [rawKey, rawValue] of Object.entries(override.group_ratios)) {
      const key = rawKey.trim()
      if (!key) continue
      if (
        typeof rawValue === 'number' &&
        Number.isFinite(rawValue) &&
        rawValue >= 0 &&
        rawValue <= MAX_BILLING_OVERRIDE_VALUE
      ) {
        group_ratios[key] = rawValue === 0 ? 0 : rawValue
      }
    }
  }

  const model_overrides: Record<string, UserModelBillingOverride> = {}
  if (
    override?.model_overrides &&
    typeof override.model_overrides === 'object' &&
    !Array.isArray(override.model_overrides)
  ) {
    for (const [rawKey, rawEntry] of Object.entries(override.model_overrides)) {
      const key = rawKey.trim()
      if (!key || typeof rawEntry !== 'object' || rawEntry === null) continue
      const mode = rawEntry.mode
      if (mode === 'fixed_price' || mode === 'multiplier') {
        if (
          typeof rawEntry.value === 'number' &&
          Number.isFinite(rawEntry.value) &&
          rawEntry.value >= 0 &&
          rawEntry.value <= MAX_BILLING_OVERRIDE_VALUE
        ) {
          model_overrides[key] = {
            mode,
            value: rawEntry.value === 0 ? 0 : rawEntry.value,
          }
        }
      } else if (mode === 'expr') {
        const expr =
          typeof rawEntry.expr === 'string' ? rawEntry.expr.trim() : ''
        if (expr) {
          model_overrides[key] = {
            mode: 'expr',
            expr,
            ignore_group_ratio: Boolean(rawEntry.ignore_group_ratio),
          }
        }
      }
    }
  }

  const result: NormalizedUserBillingOverride = {
    extra_usable_groups,
    group_ratios,
    model_overrides,
  }

  if (typeof override?.note === 'string') {
    const trimmedNote = capStringRunes(override.note.trim())
    if (trimmedNote) {
      result.note = trimmedNote
    }
  }

  if (
    typeof override?.expires_at === 'number' &&
    Number.isFinite(override.expires_at) &&
    override.expires_at > 0
  ) {
    result.expires_at = Math.floor(override.expires_at)
  }

  return result
}

/** Safely parses `billing_override` out of the user's raw `setting` JSON. */
export function readUserBillingOverride(
  setting: string | undefined
): UserBillingOverride {
  if (!setting) {
    return {
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    }
  }
  try {
    const parsed: unknown = JSON.parse(setting)
    if (typeof parsed !== 'object' || parsed === null) {
      return {
        extra_usable_groups: [],
        group_ratios: {},
        model_overrides: {},
      }
    }
    const rawOverride = (parsed as { billing_override?: unknown })
      .billing_override
    if (typeof rawOverride !== 'object' || rawOverride === null) {
      return {
        extra_usable_groups: [],
        group_ratios: {},
        model_overrides: {},
      }
    }
    return normalizeUserBillingOverride(rawOverride as UserBillingOverride)
  } catch {
    return {
      extra_usable_groups: [],
      group_ratios: {},
      model_overrides: {},
    }
  }
}

/** Counts configured rules in an in-memory `UserBillingOverride` object. */
export function countBillingOverrideRules(
  override: UserBillingOverride | undefined
): UserBillingOverrideCounts {
  const normalized = normalizeUserBillingOverride(override)
  const groups = Object.keys(normalized.group_ratios).length
  const extraGroups = normalized.extra_usable_groups.length
  const models = Object.keys(normalized.model_overrides).length
  return {
    total: groups + extraGroups + models,
    groups,
    extraGroups,
    models,
  }
}

/** Counts configured personal billing overrides in the user's `setting` JSON. */
export function countUserBillingOverrides(
  setting: string | undefined
): UserBillingOverrideCounts {
  return countBillingOverrideRules(readUserBillingOverride(setting))
}

export type UserFormValues = z.infer<typeof userFormSchema>

// ============================================================================
// Form Defaults
// ============================================================================

export const USER_FORM_DEFAULT_VALUES: UserFormValues = {
  username: '',
  display_name: '',
  password: '',
  role: 1, // Default to common user
  quota_dollars: 0,
  group: DEFAULT_GROUP,
  remark: '',
  rpm_limit: '',
  billing_override: {
    extra_usable_groups: [],
    group_ratios: {},
    model_overrides: {},
  },
  // Filled against the backend catalog at render time; see UsersMutateDrawer.
  admin_permissions: {},
}

// ============================================================================
// Form Data Transformation
// ============================================================================

/**
 * Transform form data to API payload
 */
export function transformFormDataToPayload(
  data: UserFormValues,
  userId?: number,
  catalog?: PermissionCatalog
): UserFormData & { id?: number } {
  const payload: UserFormData & { id?: number } = {
    username: data.username,
    display_name: data.display_name || data.username,
    password: data.password || undefined,
  }

  const role = userId === undefined ? data.role || 1 : (data.role ?? 0)

  // Only send the permission matrix when the target is an admin and the catalog
  // is available; without the catalog we cannot build a full matrix, so we omit
  // the field (the backend then leaves existing permissions untouched).
  if (role >= ROLE.ADMIN && catalog) {
    payload.admin_permissions = normalizeAdminPermissions(
      data.admin_permissions as AdminPermissionMatrix | undefined,
      catalog
    )
  }

  // For create: only send required fields
  if (userId === undefined) {
    payload.role = role
  } else {
    // For update: quota is adjusted atomically via /api/user/manage, not sent here
    payload.group = data.group
    payload.remark = data.remark || undefined
    const rpm = data.rpm_limit?.trim() ?? ''
    payload.rpm_limit = rpm === '' ? -1 : Number(rpm)
    // Always serialize normalized billing_override on update so deleting all
    // overrides sends empty collections, instructing the backend to clear it
    // without leaving orphaned note/expires_at fields.
    const normalizedOverride = normalizeUserBillingOverride(
      data.billing_override
    )
    const ruleCounts = countBillingOverrideRules(normalizedOverride)
    payload.billing_override =
      ruleCounts.total > 0
        ? normalizedOverride
        : {
            extra_usable_groups: [],
            group_ratios: {},
            model_overrides: {},
          }
    payload.id = userId
  }

  return payload
}

/**
 * Transform user data to form defaults. The admin permission matrix is passed
 * through as-is (the backend already returns a full matrix); it is filled against
 * the catalog at render time in UsersMutateDrawer.
 */
export function transformUserToFormDefaults(user: User): UserFormValues {
  return {
    username: user.username,
    display_name: user.display_name,
    password: '',
    role: user.role,
    quota_dollars: quotaUnitsToDollars(user.quota),
    group: user.group || DEFAULT_GROUP,
    remark: user.remark || '',
    rpm_limit: readUserRPMLimit(user.setting),
    billing_override: readUserBillingOverride(user.setting),
    admin_permissions: user.admin_permissions ?? {},
  }
}
