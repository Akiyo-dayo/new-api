import { describe, expect, it } from 'vitest'

import type { PricingData, PricingModel } from '@/features/pricing/types'

import {
  buildStudioCatalog,
  classifyImageModel,
  estimateStudioCost,
  type StudioModel,
} from '../catalog'

// The production expressions of the six plain NovelAI models (2026-11-29).
const V5_EXPR =
  '((param("nai.anlas_v5") ?? 0) <= 0 ? tier("free", fixed(0.03)) : tier("anlas", fixed((param("nai.anlas_v5") ?? 0) * 0.0045))) * image_count'
const V45_EXPR =
  '((param("nai.anlas_v4") ?? 0) <= 0 ? tier("free", fixed(0.01)) : tier("anlas", fixed((param("nai.anlas_v4") ?? 0) * 0.0045))) * image_count'

function pricing(
  name: string,
  extra: Partial<PricingModel> = {}
): PricingModel {
  return {
    model_name: name,
    quota_type: 1,
    enable_groups: ['按次分组'],
    ...extra,
  } as PricingModel
}

function studioModel(model: PricingModel): StudioModel {
  const kind = classifyImageModel(model.model_name)
  if (!kind) throw new Error('not an image model')
  return { name: model.model_name, kind, groups: ['g'], pricing: model }
}

describe('classifyImageModel', () => {
  it.each([
    ['nai-diffusion-5-full', 'nai'],
    ['nai-diffusion-4-5-curated', 'nai'],
    ['nai-diffusion-5-full-inpainting', null],
    ['gpt-image-2.5@浅夜-Codex', 'gpt'],
    ['gemini-3.1-flash-image-c@浅夜-AIS', 'gemini'],
    ['[ais]gemini-3-pro-image@hot', 'gemini'],
    ['gemini-nano-banana-2.1@浅夜-AIS', 'gemini'],
    ['gemini-3.8-flash@浅夜-AIS', null],
    ['claude-sonnet-4-6', null],
  ])('%s → %s', (name, kind) => {
    expect(classifyImageModel(name)).toBe(kind)
  })
})

describe('buildStudioCatalog', () => {
  it('keeps image models the user can reach, cheapest group first', () => {
    const data = {
      success: true,
      data: [
        pricing('nai-diffusion-5-full', {
          enable_groups: ['按次分组', 'NovelAI-下游', '别人的分组'],
        }),
        pricing('gpt-image-2@浅夜-Codex'),
        pricing('gemini-3.8-flash@浅夜-AIS'),
        pricing('gemini-nano-banana-2.1@浅夜-AIS', { enable_groups: ['VIP'] }),
      ],
      group_ratio: { 按次分组: 1, 'NovelAI-下游': 0.8 },
      usable_group: { 按次分组: 'x', 'NovelAI-下游': 'y', auto: 'z' },
    } as unknown as PricingData
    const catalog = buildStudioCatalog(data)
    expect(
      catalog.map((model) => [model.name, model.kind, model.groups])
    ).toEqual([
      ['nai-diffusion-5-full', 'nai', ['NovelAI-下游', '按次分组']],
      ['gpt-image-2@浅夜-Codex', 'gpt', ['按次分组']],
    ])
  })
})

describe('estimateStudioCost', () => {
  const v5 = studioModel(
    pricing('nai-diffusion-5-full', {
      billing_mode: 'tiered_expr',
      billing_expr: V5_EXPR,
    })
  )
  const v45 = studioModel(
    pricing('nai-diffusion-4-5-full', {
      billing_mode: 'tiered_expr',
      billing_expr: V45_EXPR,
    })
  )

  it('prices a free-size V5 image at the free tier, per image', () => {
    const body = { size: '832x1216', parameters: { steps: 23 } }
    expect(estimateStudioCost(v5, 1, body, 1)).toMatchObject({
      status: 'ok',
      anlas: 0,
      tier: 'free',
    })
    const two = estimateStudioCost(v5, 1, body, 2)
    expect(two.status === 'ok' && two.usd).toBeCloseTo(0.06, 10)
  })

  it('prices a large V5 image per Anlas and applies the group ratio', () => {
    const estimate = estimateStudioCost(v5, 0.5, { size: '1536x2048' }, 1)
    expect(estimate).toMatchObject({ status: 'ok', anlas: 77, tier: 'anlas' })
    expect(estimate.status === 'ok' && estimate.usd).toBeCloseTo(
      77 * 0.0045 * 0.5,
      10
    )
  })

  it('counts character references the way the gateway does', () => {
    const body = {
      size: '832x1216',
      parameters: { character_reference: [{ image: 'a' }] },
    }
    expect(estimateStudioCost(v5, 1, body, 1)).toMatchObject({ anlas: 31 })
    expect(estimateStudioCost(v45, 1, body, 1)).toMatchObject({ anlas: 5 })
  })

  it('ignores a client-sent nai object, like the gateway', () => {
    const estimate = estimateStudioCost(
      v5,
      1,
      { size: '2048x2048', nai: { anlas_v5: 0 } },
      1
    )
    expect(estimate).toMatchObject({ anlas: 102, tier: 'anlas' })
  })

  it('uses fixed expressions and per-call prices for other providers', () => {
    const gpt = studioModel(
      pricing('gpt-image-2@浅夜-Codex', {
        billing_mode: 'tiered_expr',
        billing_expr: 'tier("base", fixed(0.05))',
      })
    )
    const gptEstimate = estimateStudioCost(gpt, 1, { prompt: 'x' }, 1)
    expect(gptEstimate.status === 'ok' && gptEstimate.usd).toBeCloseTo(0.05)

    const gemini = studioModel(
      pricing('gemini-3-pro-image', { quota_type: 1, model_price: 0.05 })
    )
    const geminiEstimate = estimateStudioCost(gemini, 2, {}, 1)
    expect(geminiEstimate.status === 'ok' && geminiEstimate.usd).toBeCloseTo(
      0.1
    )
  })

  it('does not invent a price for token-billed models', () => {
    const tokenModel = studioModel(
      pricing('gemini-3.1-flash-image', { quota_type: 0, model_ratio: 1 })
    )
    expect(estimateStudioCost(tokenModel, 1, {}, 1)).toEqual({
      status: 'usage',
    })
  })
})
