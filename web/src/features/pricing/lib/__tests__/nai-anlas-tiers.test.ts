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

  it('price per Anlas with a computed fixed amount', () => {
    const PER = `(${P} <= 0 ? tier("free", fixed(0.03)) : tier("anlas", fixed(${P} * 0.0045))) * image_count`
    expect(compileBillingExpression(PER).status).toBe('ready')
    const tiers = parseTiersFromExpr(PER)
    expect(
      tiers.map((tier) => [
        tier.label,
        tier.fixedPrice,
        tier.perUnit,
        tier.imageCount,
        tier.conditionText,
      ])
    ).toEqual([
      ['free', 0.03, undefined, true, 'param("nai.anlas_v5") <= 0'],
      [
        'anlas',
        undefined,
        { key: 'nai.anlas_v5', price: 0.0045 },
        true,
        'param("nai.anlas_v5") > 0',
      ],
    ])
    const run = (anlas: number, imageCount = 1) => {
      const result = evaluateBillingExpression(PER, {
        request: { body: { nai: { anlas_v5: anlas } }, headers: {} },
        imageCount,
      })
      return result.status === 'success'
        ? Math.round(result.cost) / 1_000_000
        : result.status
    }
    expect(run(0)).toBe(0.03)
    expect(run(36)).toBe(0.162)
    expect(run(36, 2)).toBe(0.324)
    expect(run(201)).toBe(0.9045)
    // A negative fact never yields a negative charge.
    expect(
      evaluateBillingExpression(
        'tier("anlas", fixed((param("n") ?? 0) * 0.0045))',
        { request: { body: { n: -3 }, headers: {} } }
      ).status
    ).not.toBe('success')
  })

  it('reject computed amounts that read tokens or usage', () => {
    for (const expr of [
      'tier("bad", fixed(p * 0.01))',
      'tier("bad", fixed(0.01 + 0.02))',
      'tier("bad", fixed(param("n") * image_count))',
      'tier("bad", fixed(u("seconds") * 0.1))',
    ]) {
      expect(compileBillingExpression(expr).status, expr).not.toBe('ready')
    }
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
