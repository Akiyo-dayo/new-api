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
import { EXCLUDED_GROUPS } from '@/features/pricing/constants'
import { evaluateBillingExpression } from '@/features/pricing/lib/billing-expression/runtime'
import type { PricingData, PricingModel } from '@/features/pricing/types'

import { computeNaiFacts } from './nai-facts'

/**
 * nai:    NovelAI through nai-adapter, /v1/images/generations with parameters
 * gpt:    OpenAI image models, /v1/images/generations or /v1/images/edits
 * gemini: Gemini image models, which this site serves on /v1/chat/completions
 */
export type StudioKind = 'nai' | 'gpt' | 'gemini'

export const STUDIO_KINDS: StudioKind[] = ['nai', 'gpt', 'gemini']

export type StudioModel = {
  name: string
  kind: StudioKind
  /** Usable groups that sell the model, cheapest first. */
  groups: string[]
  pricing: PricingModel
}

export function classifyImageModel(name: string): StudioKind | null {
  const lower = name.toLowerCase()
  if (lower.includes('nai-diffusion-')) {
    // Inpainting needs a mask, which the studio does not draw.
    return lower.includes('inpainting') ? null : 'nai'
  }
  if (/gpt-image|dall-e/.test(lower)) return 'gpt'
  if (/gemini[\w.-]*image|nano-banana|imagen/.test(lower)) return 'gemini'
  return null
}

export function isNaiV5(model: string): boolean {
  return model.toLowerCase().includes('nai-diffusion-5')
}

export function groupRatioOf(data: PricingData | undefined, group: string) {
  const ratio = data?.group_ratio?.[group]
  return typeof ratio === 'number' && Number.isFinite(ratio) ? ratio : 1
}

export function buildStudioCatalog(data: PricingData | undefined) {
  if (!data?.data) return []
  const usable = Object.keys(data.usable_group ?? {}).filter(
    (group) => !EXCLUDED_GROUPS.includes(group)
  )
  const models: StudioModel[] = []
  for (const pricing of data.data) {
    const kind = classifyImageModel(pricing.model_name)
    if (!kind) continue
    const enabled = Array.isArray(pricing.enable_groups)
      ? pricing.enable_groups
      : []
    const groups = (
      enabled.includes('all')
        ? [...usable]
        : enabled.filter((group) => usable.includes(group))
    ).sort((a, b) => groupRatioOf(data, a) - groupRatioOf(data, b))
    if (groups.length === 0) continue
    models.push({ name: pricing.model_name, kind, groups, pricing })
  }
  return models.sort(
    (a, b) =>
      STUDIO_KINDS.indexOf(a.kind) - STUDIO_KINDS.indexOf(b.kind) ||
      a.name.localeCompare(b.name)
  )
}

export type StudioEstimate =
  | {
      status: 'ok'
      /** Price of the whole request in USD, group ratio included. */
      usd: number
      /** NovelAI Anlas one image costs the account (0 = free generation). */
      anlas?: number
      tier?: string
    }
  /** Billed by token usage, so there is no price before the call. */
  | { status: 'usage' }
  | { status: 'unknown'; detail?: string }

/**
 * The price the gateway will charge for `body`, computed the way the gateway
 * does: the model's billing expression (with the NovelAI request facts added
 * under `nai`, as relay/helper does) or its per-call price, times the group
 * ratio. `imageCount` is the request's `n`.
 */
export function estimateStudioCost(
  model: StudioModel,
  groupRatio: number,
  body: Record<string, unknown>,
  imageCount: number
): StudioEstimate {
  const pricing = model.pricing
  const facts = model.kind === 'nai' ? computeNaiFacts(body) : undefined
  let anlas: number | undefined
  if (facts) anlas = isNaiV5(model.name) ? facts.anlas_v5 : facts.anlas_v4
  if (pricing.billing_mode === 'tiered_expr' && pricing.billing_expr) {
    const expression = pricing.billing_expr
    const requestBody = expression.includes('nai.')
      ? { ...body, nai: facts ?? computeNaiFacts(body) }
      : body
    const result = evaluateBillingExpression(expression, {
      imageCount,
      request: { body: requestBody },
    })
    if (result.status !== 'success') {
      return { status: 'unknown', detail: result.status }
    }
    if (result.billingUnit !== 'request') return { status: 'usage' }
    return {
      status: 'ok',
      usd: (result.cost / 1_000_000) * groupRatio,
      anlas,
      tier: result.matchedTier || undefined,
    }
  }
  if (pricing.quota_type === 1 && typeof pricing.model_price === 'number') {
    // Per-call prices count every image of an images request.
    const calls = model.kind === 'gemini' ? 1 : imageCount
    return {
      status: 'ok',
      usd: pricing.model_price * calls * groupRatio,
      anlas,
    }
  }
  return { status: 'usage' }
}
