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

import type { AdminPermissionMatrix } from '@/lib/admin-permissions'

// ============================================================================
// User Billing Override Schema & Types
// ============================================================================

export const userModelOverrideModeSchema = z.enum([
  'fixed_price',
  'multiplier',
  'expr',
])
export type UserModelOverrideMode = z.infer<typeof userModelOverrideModeSchema>

export const MAX_BILLING_OVERRIDE_VALUE = 1_000_000

export const userModelBillingOverrideSchema = z.object({
  mode: userModelOverrideModeSchema,
  value: z.number().min(0).max(MAX_BILLING_OVERRIDE_VALUE).optional(),
  expr: z.string().optional(),
  ignore_group_ratio: z.boolean().optional(),
})
export type UserModelBillingOverride = z.infer<
  typeof userModelBillingOverrideSchema
>

export const userBillingOverrideSchema = z.object({
  note: z
    .string()
    .refine((val) => [...val.trim()].length <= 255, {
      message: 'Memo must be at most 255 characters',
    })
    .optional(),
  expires_at: z.number().int().min(0).optional(),
  extra_usable_groups: z.array(z.string()).optional(),
  group_ratios: z
    .record(z.string(), z.number().min(0).max(MAX_BILLING_OVERRIDE_VALUE))
    .optional(),
  model_overrides: z
    .record(z.string(), userModelBillingOverrideSchema)
    .optional(),
})
export type UserBillingOverride = z.infer<typeof userBillingOverrideSchema>

// ============================================================================
// Special Pricing & Group Risk Ledger Types
// ============================================================================

export type SpecialPricingRiskFlag =
  | 'free_zero'
  | 'deep_discount'
  | 'above_public'
  | 'expired'
  | 'expiring_soon'

export interface SpecialPricingGroupRule {
  source: 'personal_override' | 'user_group' | 'group_group_ratio'
  target_group: string
  public_ratio: number
  public_ratio_configured: boolean
  effective_ratio: number
  discount_ratio?: number | null
  risk_flags: SpecialPricingRiskFlag[]
}

export interface SpecialPricingExtraGroup {
  source: 'personal_override' | 'group_special_usable'
  group: string
  action: 'add' | 'remove'
  description?: string
}

export interface SpecialPricingModelRule {
  model_name: string
  mode: 'fixed_price' | 'multiplier' | 'expr'
  value?: number
  expr?: string
  ignore_group_ratio?: boolean
  public_summary: string
  public_fixed_price?: number | null
  effective_summary: string
  discount_ratio?: number | null
  risk_flags: SpecialPricingRiskFlag[]
}

export interface SpecialPricingUserItem {
  user_id: number
  username: string
  display_name: string
  status: number
  group: string
  is_special_user_group: boolean
  user_group_base_ratio: number
  user_group_has_ratio: boolean
  quota: number
  used_quota: number
  request_count: number
  remark?: string
  override_note?: string
  expires_at?: number
  is_expired: boolean
  is_expiring_soon: boolean
  risk_flags: SpecialPricingRiskFlag[]
  group_rules: SpecialPricingGroupRule[]
  extra_groups: SpecialPricingExtraGroup[]
  model_rules: SpecialPricingModelRule[]
}

export interface SpecialPricingOverviewData {
  generated_at: number
  summary: {
    total_special_users: number
    personal_override_users: number
    special_group_users: number
    free_zero_users: number
    deep_discount_users: number
    expired_or_expiring_users: number
    total_used_quota: number
  }
  items: SpecialPricingUserItem[]
}

// ============================================================================
// User Schema & Types
// ============================================================================

/** User status: 1 = enabled, 2 = disabled, 3+ = other states */
export const userStatusSchema = z.number()
export type UserStatus = z.infer<typeof userStatusSchema>

/** User role: 1 = common user, 10 = admin, 100 = root */
export const userRoleSchema = z.number()
export type UserRole = z.infer<typeof userRoleSchema>

export const userSchema = z.object({
  id: z.number(),
  username: z.string(),
  display_name: z.string(),
  password: z.string().optional(),
  github_id: z.string().optional(),
  oidc_id: z.string().optional(),
  wechat_id: z.string().optional(),
  telegram_id: z.string().optional(),
  email: z.string().optional(),
  quota: z.number(),
  used_quota: z.number(),
  request_count: z.number(),
  group: z.string(),
  aff_code: z.string().optional(),
  aff_count: z.number().optional(),
  aff_quota: z.number().optional(),
  aff_history_quota: z.number().optional(),
  inviter_id: z.number().optional(),
  linux_do_id: z.string().optional(),
  status: userStatusSchema,
  role: userRoleSchema,
  created_at: z.number().optional(),
  updated_at: z.number().optional(),
  last_login_at: z.number().optional(),
  DeletedAt: z.any().nullable().optional(),
  remark: z.string().optional(),
  /** Raw user settings JSON; the admin-owned rpm_limit lives here. */
  setting: z.string().optional(),
  admin_permissions: z
    .record(z.string(), z.record(z.string(), z.boolean()))
    .optional(),
})
export type User = z.infer<typeof userSchema>

export const userListSchema = z.array(userSchema)

// ============================================================================
// API Request/Response Types
// ============================================================================

/** Generic API response */
export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  data?: T
}

export type UserSortBy =
  | 'id'
  | 'username'
  | 'quota'
  | 'group'
  | 'created_at'
  | 'last_login_at'

export type UserSortOrder = 'asc' | 'desc'

export interface GetUsersParams {
  p?: number
  page_size?: number
  sort_by?: UserSortBy
  sort_order?: UserSortOrder
  has_billing_override?: boolean
}

export interface GetUsersResponse {
  success: boolean
  message?: string
  data?: {
    items: User[]
    total: number
    page: number
    page_size: number
  }
}

export interface SearchUsersParams {
  keyword?: string
  group?: string
  role?: string
  status?: string
  p?: number
  page_size?: number
  sort_by?: UserSortBy
  sort_order?: UserSortOrder
  has_billing_override?: boolean
}

export interface UserFormData {
  username: string
  display_name: string
  password?: string
  role?: number // Only used when creating user
  quota?: number // Only used when updating user
  group?: string // Only used when updating user
  remark?: string // Only used when updating user
  /** Only used when updating user: -1 clears the per-user RPM, 0 = unlimited. */
  rpm_limit?: number
  /** Only used when updating user: normalized personal billing & group overrides. */
  billing_override?: UserBillingOverride
  admin_permissions?: AdminPermissionMatrix
}

export type ManageUserAction =
  | 'promote'
  | 'demote'
  | 'enable'
  | 'disable'
  | 'delete'
  | 'add_quota'

export type QuotaAdjustMode = 'add' | 'subtract' | 'override'

export interface ManageUserQuotaPayload {
  id: number
  action: 'add_quota'
  mode: QuotaAdjustMode
  value: number
}

// ============================================================================
// Dialog Types
// ============================================================================

export type UsersDialogType = 'create' | 'update' | 'delete'
