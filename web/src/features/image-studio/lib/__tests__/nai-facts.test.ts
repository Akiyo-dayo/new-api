import { describe, expect, it } from 'vitest'

import { computeNaiFacts } from '../nai-facts'

// The cases of TestComputeNAIFacts in relay/helper/nai_billing_facts_test.go:
// the studio's estimate must use the numbers the gateway bills with.
const GO_CASES: [string, unknown, number[], boolean, number, number][] = [
  // name, body, [width, height, pixels, steps, refs, vibes, units], free, v4, v5
  [
    'free size, default steps',
    { size: '832x1216' },
    [832, 1216, 1011712, 23, 0, 0, 17],
    true,
    0,
    0,
  ],
  [
    '1088x1920',
    { size: '1088x1920' },
    [1088, 1920, 2088960, 23, 0, 0, 34],
    false,
    34,
    51,
  ],
  [
    '1536x2048',
    { size: '1536x2048' },
    [1536, 2048, 3145728, 23, 0, 0, 51],
    false,
    51,
    77,
  ],
  [
    '2048x2048',
    { size: '2048x2048' },
    [2048, 2048, 4194304, 23, 0, 0, 68],
    false,
    68,
    102,
  ],
  [
    '50 steps at a free size',
    { size: '832x1216', parameters: { steps: 50 } },
    [832, 1216, 1011712, 50, 0, 0, 33],
    false,
    33,
    50,
  ],
  [
    'references end V5 free generation',
    { parameters: { character_reference: [{ image: 'a' }, { image: 'b' }] } },
    [0, 0, 1048576, 23, 2, 0, 17],
    true,
    10,
    36,
  ],
  [
    'single reference object',
    { parameters: { character_reference: { image: 'a' } } },
    [0, 0, 1048576, 23, 1, 0, 17],
    true,
    5,
    31,
  ],
  [
    'native body',
    {
      input: 'x',
      parameters: {
        width: 1024,
        height: 1536,
        steps: 28,
        director_reference_images: ['a'],
      },
    },
    [1024, 1536, 1572864, 28, 1, 0, 30],
    false,
    35,
    50,
  ],
  [
    'larger of size and native width/height',
    { size: '832x1216', parameters: { width: 1024, height: 1536 } },
    [1024, 1536, 1572864, 23, 0, 0, 26],
    false,
    26,
    39,
  ],
  [
    'largest steps wins',
    { parameters: { steps: 20 }, extra_fields: { steps: 40 }, steps: 30 },
    [0, 0, 1048576, 40, 0, 0, 28],
    false,
    28,
    42,
  ],
  [
    'numeric string steps',
    { parameters: { steps: '40' } },
    [0, 0, 1048576, 40, 0, 0, 28],
    false,
    28,
    42,
  ],
  ['auto size', { size: 'auto' }, [0, 0, 1048576, 23, 0, 0, 17], true, 0, 0],
  [
    'references and vibes in every place',
    {
      character_reference: ['a'],
      extra_fields: {
        character_reference: ['b'],
        vibe_transfer: [{ image: 'v' }],
      },
      parameters: { reference_image_multiple: ['v1', 'v2'] },
    },
    [0, 0, 1048576, 23, 2, 3, 17],
    true,
    10,
    36,
  ],
  ['not an object', 'not json', [0, 0, 1048576, 23, 0, 0, 17], true, 0, 0],
  [
    'fractional and negative values ignored',
    { size: '-5x9', parameters: { steps: 28.5, width: -1, height: 1024 } },
    [0, 0, 1048576, 23, 0, 0, 17],
    true,
    0,
    0,
  ],
]

describe('computeNaiFacts mirrors the gateway', () => {
  it.each(GO_CASES)('%s', (_name, body, numbers, free, anlasV4, anlasV5) => {
    const [width, height, pixels, steps, refs, vibes, units] = numbers
    expect(computeNaiFacts(body)).toEqual({
      width,
      height,
      pixels,
      steps,
      refs,
      vibes,
      free,
      units,
      anlas_v4: anlasV4,
      anlas_v5: anlasV5,
    })
  })
})
