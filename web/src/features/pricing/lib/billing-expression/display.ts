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
import type { BillingUsageSchema } from '../../types'
import { compileBillingExpression } from './parser'
import { evaluateBillingCondition } from './runtime'
import {
  TIME_FUNCTIONS,
  expressionDependencies,
  type ExpressionNode,
  type CompiledBillingExpression,
  type TokenVariable,
} from './types'

export type TokenTierCondition = {
  var: 'p' | 'c' | 'len'
  op: '<' | '<=' | '>' | '>='
  value: number
}
export type TokenTier = {
  conditionText?: string
  imageCount?: boolean
  billingUnit?: 'token' | 'request'
  fixedPrice?: number
  /** fixed(param("k") * price): the request price is price per unit of request fact k. */
  perUnit?: { key: string; price: number }
  label: string
  conditions: TokenTierCondition[]
  prices: Partial<Record<TokenVariable, number>>
}
export type TimeTokenTier = TokenTier & {
  conditionText: string
  timeConditions: { condition: ExpressionNode; matches: boolean }[]
}

export function flattenBinary(
  node: ExpressionNode,
  operator: string
): ExpressionNode[] {
  if (node.kind !== 'binary' || node.operator !== operator) return [node]
  return [
    ...flattenBinary(node.left, operator),
    ...flattenBinary(node.right, operator),
  ]
}

function tokenConditions(node: ExpressionNode): TokenTierCondition[] | null {
  const conditions: TokenTierCondition[] = []
  for (const part of flattenBinary(node, '&&')) {
    if (
      part.kind !== 'binary' ||
      !['<', '<=', '>', '>='].includes(part.operator) ||
      part.left.kind !== 'variable' ||
      !['p', 'c', 'len'].includes(part.left.name) ||
      part.right.kind !== 'literal' ||
      typeof part.right.value !== 'number' ||
      part.right.value < 0
    ) {
      return null
    }
    conditions.push({
      var: part.left.name as TokenTierCondition['var'],
      op: part.operator as TokenTierCondition['op'],
      value: part.right.value,
    })
  }
  return conditions
}

export type ParamComparison = {
  key: string
  op: '<' | '<=' | '>' | '>='
  value: number
}

/** `param("k") op N` or `(param("k") ?? 0) op N`: a request-fact threshold. */
export function readParamComparison(
  node: ExpressionNode
): ParamComparison | null {
  if (
    node.kind !== 'binary' ||
    !['<', '<=', '>', '>='].includes(node.operator) ||
    node.right.kind !== 'literal' ||
    typeof node.right.value !== 'number'
  ) {
    return null
  }
  const key = readParamKey(node.left)
  if (key === null) return null
  return {
    key,
    op: node.operator as ParamComparison['op'],
    value: node.right.value,
  }
}

/** The key of `param("k")` or `param("k") ?? <number>`. */
function readParamKey(node: ExpressionNode): string | null {
  let input = node
  if (
    input.kind === 'binary' &&
    input.operator === '??' &&
    input.right.kind === 'literal' &&
    typeof input.right.value === 'number'
  ) {
    input = input.left
  }
  if (
    input.kind !== 'call' ||
    input.name !== 'param' ||
    input.args[0]?.kind !== 'literal' ||
    typeof input.args[0].value !== 'string'
  ) {
    return null
  }
  return input.args[0].value
}

/** `param("k") * price` (either order): a price per unit of a request fact. */
function readPerUnitAmount(
  node: ExpressionNode
): { key: string; price: number } | null {
  if (node.kind !== 'binary' || node.operator !== '*') return null
  for (const [input, factor] of [
    [node.left, node.right],
    [node.right, node.left],
  ]) {
    const key = readParamKey(input)
    const price = nonnegativePriceLiteral(factor)
    if (key !== null && price !== null) return { key, price }
  }
  return null
}

function paramConditionText(condition: ParamComparison): string {
  return `param(${JSON.stringify(condition.key)}) ${condition.op} ${condition.value}`
}

function nonnegativePriceLiteral(node: ExpressionNode): number | null {
  if (
    node.kind === 'literal' &&
    typeof node.value === 'number' &&
    node.value >= 0
  ) {
    return node.value
  }
  if (
    node.kind === 'unary' &&
    node.operator === '-' &&
    node.operand.kind === 'literal' &&
    node.operand.value === 0
  ) {
    return -0
  }
  return null
}

function tokenTier(
  node: ExpressionNode,
  conditions: TokenTierCondition[]
): TokenTier | null {
  if (
    node.kind !== 'call' ||
    node.name !== 'tier' ||
    node.args[0]?.kind !== 'literal' ||
    typeof node.args[0].value !== 'string'
  ) {
    return null
  }
  const prices: TokenTier['prices'] = {}
  const body = node.args[1]
  if (
    body.kind === 'call' &&
    body.name === 'fixed' &&
    body.args[0].kind === 'literal' &&
    typeof body.args[0].value === 'number'
  ) {
    return {
      label: node.args[0].value,
      conditions,
      prices,
      billingUnit: 'request',
      fixedPrice: body.args[0].value,
    }
  }
  if (body.kind === 'call' && body.name === 'fixed') {
    const perUnit = readPerUnitAmount(body.args[0])
    if (!perUnit) return null
    return {
      label: node.args[0].value,
      conditions,
      prices,
      billingUnit: 'request',
      perUnit,
    }
  }
  for (const term of flattenBinary(node.args[1], '+')) {
    if (term.kind !== 'binary' || term.operator !== '*') {
      return null
    }
    let input = term.left
    let price = nonnegativePriceLiteral(term.right)
    if (price === null) {
      price = nonnegativePriceLiteral(term.left)
      if (price === null) return null
      input = term.right
    }
    let variable: TokenVariable
    if (
      input.kind === 'variable' &&
      input.name !== 'len' &&
      input.name !== 'image_count'
    ) {
      variable = input.name
    } else {
      if (
        input.kind !== 'call' ||
        input.name !== 'max' ||
        input.args.length !== 2
      ) {
        return null
      }
      let remainder = input.args[0]
      if (remainder.kind === 'literal' && remainder.value === 0) {
        remainder = input.args[1]
      } else if (
        input.args[1].kind !== 'literal' ||
        input.args[1].value !== 0
      ) {
        return null
      }
      if (
        remainder.kind !== 'binary' ||
        remainder.operator !== '-' ||
        remainder.left.kind !== 'variable' ||
        remainder.left.name !== 'len' ||
        remainder.right.kind !== 'variable' ||
        remainder.right.name !== 'ai'
      ) {
        return null
      }
      variable = 'p'
    }
    const combined = (prices[variable] ?? 0) + price
    if (!Number.isFinite(combined)) return null
    prices[variable] = combined
  }
  if (Object.keys(prices).length === 0) return null
  return { label: node.args[0].value, conditions, prices }
}

/** Legacy token summary contract: ordered linear chain, never a minimum or partial price extraction. */
export function readTokenTierChain(node: ExpressionNode): TokenTier[] | null {
  if (
    node.kind === 'conditional' &&
    node.condition.kind === 'binary' &&
    node.condition.operator === '||'
  ) {
    const inputs = [node.condition.left, node.condition.right]
    const present = new Set<string>()
    for (const part of inputs) {
      if (
        part.kind === 'binary' &&
        part.operator === '>' &&
        part.left.kind === 'variable' &&
        (part.left.name === 'ai' || part.left.name === 'ao') &&
        part.right.kind === 'literal' &&
        part.right.value === 0
      ) {
        present.add(part.left.name)
      }
    }
    if (present.size === 2) {
      const audio = tokenTier(node.yes, [])
      const text = tokenTier(node.no, [])
      if (audio && text) {
        return [
          { ...audio, conditionText: 'Audio requests' },
          { ...text, conditionText: 'Text-only requests' },
        ]
      }
    }
  }
  if (node.kind === 'binary' && node.operator === '*') {
    const factors = flattenBinary(node, '*')
    const numeric = factors.filter(
      (factor) => nonnegativePriceLiteral(factor) !== null
    )
    if (numeric.length > 0) {
      const pricing = factors.filter(
        (factor) => nonnegativePriceLiteral(factor) === null
      )
      if (pricing.length !== 1) return null
      const multiplier = numeric.reduce(
        (value, factor) => value * (nonnegativePriceLiteral(factor) ?? 0),
        1
      )
      if (!Number.isFinite(multiplier)) return null
      const tiers = readTokenTierChain(pricing[0])
      if (!tiers) return null
      return tiers.map((tier) => ({
        ...tier,
        ...(tier.fixedPrice === undefined
          ? {}
          : { fixedPrice: tier.fixedPrice * multiplier }),
        ...(tier.perUnit === undefined
          ? {}
          : {
              perUnit: {
                ...tier.perUnit,
                price: tier.perUnit.price * multiplier,
              },
            }),
        prices: Object.fromEntries(
          Object.entries(tier.prices).map(([key, price]) => [
            key,
            price * multiplier,
          ])
        ),
      }))
    }
    for (const [factor, pricing] of [
      [node.left, node.right],
      [node.right, node.left],
    ]) {
      if (factor.kind === 'variable' && factor.name === 'image_count') {
        return (
          readTokenTierChain(pricing)?.map((tier) => ({
            ...tier,
            imageCount: true,
          })) ?? null
        )
      }
    }
  }
  const tiers: TokenTier[] = []
  let remaining = node
  // A chain may also step on one request fact, e.g. Anlas brackets:
  // param("nai.anlas_v5") <= 0 ? tier("free", fixed(0.03)) : ... <= 20 ? ... : tier("A300+", fixed(1.5)).
  // Those tiers carry no token conditions; the threshold travels as conditionText.
  let lastParam: ParamComparison | null = null
  while (remaining.kind === 'conditional') {
    const conditions = tokenConditions(remaining.condition)
    const param = conditions ? null : readParamComparison(remaining.condition)
    if (!conditions && !param) return null
    const tier = tokenTier(remaining.yes, conditions ?? [])
    if (!tier) return null
    if (param) {
      tier.conditionText = paramConditionText(param)
      lastParam = param
    }
    tiers.push(tier)
    remaining = remaining.no
  }
  const fallback = tokenTier(remaining, [])
  if (!fallback) return null
  if (lastParam && (lastParam.op === '<=' || lastParam.op === '<')) {
    fallback.conditionText = paramConditionText({
      ...lastParam,
      op: lastParam.op === '<=' ? '>' : '>=',
    })
  }
  return [...tiers, fallback]
}

export function isTimeCondition(node: ExpressionNode): boolean {
  const dependencies = expressionDependencies(node)
  return (
    dependencies.variables.size === 0 &&
    [...dependencies.functions].some((name) =>
      (TIME_FUNCTIONS as readonly string[]).includes(name)
    ) &&
    [...dependencies.functions].every((name) =>
      [...TIME_FUNCTIONS, 'min', 'max', 'abs', 'ceil', 'floor'].includes(name)
    )
  )
}

function timeTierBranches(
  compiled: CompiledBillingExpression,
  node: ExpressionNode,
  path: TimeTokenTier['timeConditions']
): TimeTokenTier[] | null {
  if (node.kind === 'conditional' && isTimeCondition(node.condition)) {
    const yes = timeTierBranches(compiled, node.yes, [
      ...path,
      { condition: node.condition, matches: true },
    ])
    const no = timeTierBranches(compiled, node.no, [
      ...path,
      { condition: node.condition, matches: false },
    ])
    if (!yes || !no) return null
    return [...yes, ...no]
  }
  const tiers = readTokenTierChain(node)
  if (!tiers || path.length === 0) return null
  const timeDescription = path
    .map(({ condition, matches }) => {
      const source = compiled.source.slice(condition.start, condition.end)
      return matches ? `(${source})` : `!(${source})`
    })
    .join(' && ')
  return tiers.map((tier) => ({
    ...tier,
    timeConditions: path,
    conditionText: [
      timeDescription,
      ...tier.conditions.map(
        (condition) => `${condition.var} ${condition.op} ${condition.value}`
      ),
    ].join(' && '),
  }))
}

export function readTimeTokenPricing(
  source: string,
  now?: Date
): { tiers: TimeTokenTier[]; currentTiers: TimeTokenTier[] } | null {
  const compiled = compileBillingExpression(source)
  if (compiled.status !== 'ready') return null
  const tiers = timeTierBranches(compiled, compiled.ast, [])
  if (!tiers) return null
  const currentTiers = now
    ? tiers.filter((tier) =>
        tier.timeConditions.every(
          ({ condition, matches }) =>
            evaluateBillingCondition(compiled, condition, now) === matches
        )
      )
    : []
  return { tiers, currentTiers }
}

export type TaskTier = {
  conditionText?: string
  label: string
  conditions: { field: string; value: string }[]
  constant: number
  unitPrices: Record<string, number>
}

/** `unreachable` marks a branch that can never match a request, so callers skip
 * it instead of rejecting the chain: an enum value the schema no longer declares,
 * or `true` on a fact the profile dropped. A plugin keeps reporting a dropped
 * boolean as `false` and a dropped enum as the value the matrix editor listed
 * first, so other conditions on dropped facts are left out and the first branch
 * for the remaining conditions wins. */
function taskConditions(
  node: ExpressionNode,
  schema: BillingUsageSchema,
  includeBoolean: boolean
): TaskTier['conditions'] | 'unreachable' | null {
  const conditions: TaskTier['conditions'] = []
  let reachable = true
  for (const term of flattenBinary(node, '&&')) {
    if (
      term.kind !== 'binary' ||
      term.operator !== '==' ||
      term.left.kind !== 'call' ||
      term.left.name !== 'u' ||
      term.left.args[0].kind !== 'literal' ||
      typeof term.left.args[0].value !== 'string' ||
      term.right.kind !== 'literal'
    ) {
      return null
    }
    const field = term.left.args[0].value
    const definition = schema[field]
    const value = term.right.value
    if (!definition) {
      if (value === true) reachable = false
      else if (value !== false && typeof value !== 'string') return null
      continue
    }
    if (definition.type === 'boolean') {
      if (!includeBoolean || typeof value !== 'boolean') return null
    } else if (typeof value !== 'string' || !definition.enum) {
      return null
    } else if (!definition.enum.includes(value)) {
      reachable = false
    }
    conditions.push({ field, value: String(value) })
  }
  return reachable ? conditions : 'unreachable'
}

function taskTier(
  node: ExpressionNode,
  conditions: TaskTier['conditions'],
  schema: BillingUsageSchema
): TaskTier | null {
  if (
    node.kind !== 'call' ||
    node.name !== 'tier' ||
    node.args[0].kind !== 'literal' ||
    typeof node.args[0].value !== 'string'
  ) {
    return null
  }
  let constant = 0
  let hasConstant = false
  const unitPrices: Record<string, number> = {}
  for (let term of flattenBinary(node.args[1], '+')) {
    const literal = nonnegativePriceLiteral(term)
    if (literal !== null) {
      if (hasConstant) return null
      hasConstant = true
      constant = literal
      continue
    }
    const scaled = term.kind === 'binary' && term.operator === '/'
    if (scaled && term.kind === 'binary') {
      if (term.right.kind !== 'literal' || term.right.value !== 1000000) {
        return null
      }
      term = term.left
    }
    if (
      term.kind !== 'binary' ||
      term.operator !== '*' ||
      term.left.kind !== 'call' ||
      term.left.name !== 'u' ||
      term.left.args[0].kind !== 'literal' ||
      typeof term.left.args[0].value !== 'string' ||
      nonnegativePriceLiteral(term.right) === null
    ) {
      return null
    }
    const field = term.left.args[0].value
    const definition = schema[field]
    // A plugin keeps reporting a count its profile dropped as zero.
    if (!definition) continue
    if (
      definition.type !== 'number' ||
      !definition.unit ||
      Object.hasOwn(unitPrices, field)
    ) {
      return null
    }
    if ((definition.unit === 'token') !== scaled) return null
    unitPrices[field] = nonnegativePriceLiteral(term.right) ?? 0
  }
  if (Object.keys(unitPrices).length === 0) return null
  return { label: node.args[0].value, conditions, constant, unitPrices }
}

/** Keep task summaries limited to schema-backed enum tiers and canonical scaled units.
 * Unreachable branches and branches an earlier one shadows are dropped, and a
 * branch left without conditions ends the chain as its fallback, so a narrowed
 * plugin schema keeps the remaining tiers editable. */
export function readTaskTierChain(
  node: ExpressionNode,
  schema: BillingUsageSchema,
  includeBoolean: boolean
): TaskTier[] | null {
  const tiers: TaskTier[] = []
  let remaining = node
  while (remaining.kind === 'conditional') {
    const conditions = taskConditions(
      remaining.condition,
      schema,
      includeBoolean
    )
    if (conditions === null) return null
    const reachable =
      conditions !== 'unreachable' &&
      !tiers.some((earlier) =>
        earlier.conditions.every((condition) =>
          conditions.some(
            ({ field, value }) =>
              field === condition.field && value === condition.value
          )
        )
      )
    if (reachable) {
      const tier = taskTier(remaining.yes, conditions, schema)
      if (!tier) return null
      if (conditions.length === 0) return [...tiers, tier]
      tiers.push(tier)
    }
    remaining = remaining.no
  }
  const fallback = taskTier(remaining, [], schema)
  if (!fallback) return null
  return [...tiers, fallback]
}
