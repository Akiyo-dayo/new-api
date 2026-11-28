import { describe, expect, it } from 'vitest'

import { parseTiersFromExpr } from '../billing-expr'
import { formatBillingCondition } from '../billing-expression/condition-display'
import { compileBillingExpression } from '../billing-expression/parser'
import { evaluateBillingExpression } from '../billing-expression/runtime'

// Shape of the live NovelAI expressions: one chain on a request fact, ?? 0 guarded.
const P = '(param("nai.anlas_v5") ?? 0)'
const EXPR = `(${P} <= 0 ? tier("free", fixed(0.03)) : ${P} <= 20 ? tier("A20", fixed(0.09)) : ${P} <= 25 ? tier("A25", fixed(0.1125)) : tier("A300+", fixed(1.5))) * image_count`

const t = (key: string) => key

describe('Anlas bracket expressions', () => {
  it('compile with ??', () => {
    expect(compileBillingExpression(EXPR).status).toBe('ready')
  })

  it('evaluate like the backend, ?? included', () => {
    const run = (body: unknown, imageCount = 1) => {
      const result = evaluateBillingExpression(EXPR, {
        request: { body, headers: {} },
        imageCount,
      })
      return result.status === 'success'
        ? [result.matchedTier, Math.round(result.cost / 10) / 100000]
        : [result.status]
    }
    expect(run({ nai: { anlas_v5: 0 } })).toEqual(['free', 0.03])
    expect(run({ nai: { anlas_v5: 21 } })).toEqual(['A25', 0.1125])
    expect(run({ nai: { anlas_v5: 999 } })).toEqual(['A300+', 1.5])
    expect(run({})).toEqual(['free', 0.03])
  })

  it('expand into per-image tiers instead of a raw expression', () => {
    const tiers = parseTiersFromExpr(EXPR)
    expect(
      tiers.map((tier) => [
        tier.label,
        tier.fixedPrice,
        tier.imageCount,
        tier.conditionText,
      ])
    ).toEqual([
      ['free', 0.03, true, 'param("nai.anlas_v5") <= 0'],
      ['A20', 0.09, true, 'param("nai.anlas_v5") <= 20'],
      ['A25', 0.1125, true, 'param("nai.anlas_v5") <= 25'],
      ['A300+', 1.5, true, 'param("nai.anlas_v5") > 25'],
    ])
  })

  it('describe the brackets in words', () => {
    expect(formatBillingCondition('param("nai.anlas_v5") <= 0', t)).toBe(
      'No Anlas used'
    )
    expect(formatBillingCondition('param("nai.anlas_v4") <= 20', t)).toBe(
      'Anlas used ≤ 20'
    )
    expect(formatBillingCondition('param("nai.anlas_v5") > 300', t)).toBe(
      'Anlas used > 300'
    )
  })

  it('leave token chains unchanged', () => {
    const tiers = parseTiersFromExpr(
      'p <= 200000 ? tier("short", p * 1 + c * 2) : tier("long", p * 2 + c * 4)'
    )
    expect(tiers.map((tier) => [tier.label, tier.conditionText])).toEqual([
      ['short', undefined],
      ['long', undefined],
    ])
  })
})
