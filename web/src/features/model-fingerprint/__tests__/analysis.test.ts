import { readFileSync } from 'node:fs'

import { describe, expect, it } from 'vitest'

import { generateChallenges } from '../vendor/challenge-browser'
import { decodeDetector } from '../vendor/detector-codec'
import {
  analyzeSharedOutputs,
  supportsSharedDetector,
} from '../vendor/shared-detector'
import type { Bank } from '../vendor/types'

const bank = JSON.parse(
  readFileSync('public/fingerprint/bank.json', 'utf8')
) as Bank
const detector = decodeDetector(
  new Uint8Array(readFileSync('public/fingerprint/detector.bin'))
)
const text = Array.from({ length: 300 }, (_, i) =>
  String(((i * 37 + 17) % 355) + 1)
).join(' ')
const outputs = [1, 2, 3].map(() => ({ text, expected_count: 300 }))

describe('pinned fingerprint runtime', () => {
  it('creates three independently sized challenges within the upstream sampling range', () => {
    const challenges = generateChallenges()
    expect(challenges).toHaveLength(3)
    expect(new Set(challenges.map((c) => c.expected_count)).size).toBe(3)
    for (const challenge of challenges) {
      expect(challenge.expected_count).toBeGreaterThanOrEqual(292)
      expect(challenge.expected_count).toBeLessThanOrEqual(332)
      expect(challenge.prompt).toContain(String(challenge.expected_count))
    }
  })
  it('ranks every reference candidate and binds calibration to the pinned detector', () => {
    expect(supportsSharedDetector(bank, detector)).toBe(true)
    const result = analyzeSharedOutputs(outputs, bank, detector)
    expect(result.results).toHaveLength(bank.models.length)
    expect(result.used_outputs).toBe(3)
    expect(result.results.every((r) => Number.isFinite(r.score))).toBe(true)
    expect(
      result.results.reduce((sum, r) => sum + (r.probability ?? 0), 0)
    ).toBeCloseTo(1)
    expect(result.evidence.insufficient).toBe(true)
  })
  it('rejects mismatched reference metadata and does not invent confidence for partial samples', () => {
    expect(() =>
      analyzeSharedOutputs(outputs, { ...bank, built_at: 'wrong' }, detector)
    ).toThrow()
    const partial = analyzeSharedOutputs(
      [
        outputs[0],
        { text: '', expected_count: 300 },
        { text: '1', expected_count: 300 },
      ],
      bank,
      detector,
      { allowPartial: true }
    )
    expect(partial.used_outputs).toBe(1)
    expect(partial.results.every((r) => r.probability === null)).toBe(true)
    expect(
      analyzeSharedOutputs(
        [{ text: '1 2', expected_count: 300 }],
        bank,
        detector
      ).results
    ).toEqual([])
  })
  it('matches upstream transition-aware WASM rerank conformance output', () => {
    expect(detector.rerank_version).toBe(2)
    expect(detector.rerank?.length).toBe(bank.models.length)
    const haikuOutputs = [
      {
        text: '```json\n[47, 203, 12, 289, 156, 84, 231, 19, 312, 105, 248, 73, 167, 326, 41, 198, 82, 264, 137, 355, 29, 214, 91, 172, 303, 118, 256, 68, 185, 339, 34, 227, 142, 301, 77, 210, 163, 49, 274, 120, 8, 195, 337, 61, 235, 89, 152, 316, 26, 178, 98, 270, 145, 313, 55, 222, 176, 104, 281, 38, 244, 129, 352, 67, 189, 131, 298, 51, 269, 206, 86, 320, 16, 273, 139, 99, 347, 44, 217, 170, 304, 72, 328, 123, 57, 242, 191, 365, 79, 151, 224, 102, 288, 62, 241, 168, 113, 294, 35, 247, 154, 318, 21, 309, 96, 259, 140, 181, 76, 333, 27, 201, 134, 324, 54, 266, 111, 194, 353, 88, 264, 175, 60, 237, 122, 290, 69, 251, 159, 309, 37, 212, 197, 83, 327, 50, 229, 142, 268, 108, 295, 46, 222, 136, 351, 65, 278, 119, 292, 30, 244, 173, 101, 331, 42, 258, 127, 205, 87, 315, 23, 310, 148, 276, 64, 186, 335, 33, 219, 161, 298, 78, 250, 138, 314, 53, 225, 109, 274, 72, 344, 18, 262, 94, 322, 124, 199, 365, 39, 267, 151, 297, 85, 235, 170, 117, 289, 22, 204, 177, 63, 328, 40, 255, 143, 300, 69, 216, 134, 279, 98, 352, 45, 271, 158, 307, 11, 232, 186, 103, 337, 56, 245, 128, 293, 74, 182, 115, 355, 20, 266, 141, 310, 81, 258, 166, 321, 28, 201, 193, 75, 348, 52, 238, 165, 304, 36, 223]\n```',
        expected_count: 241,
      },
      {
        text: '```json\n[47, 289, 156, 312, 93, 201, 328, 64, 271, 18, 339, 102, 245, 167, 291, 52, 213, 344, 79, 126, 298, 41, 178, 315, 88, 267, 139, 223, 352, 73, 194, 119, 304, 31, 256, 142, 209, 76, 333, 165, 281, 98, 51, 229, 346, 137, 284, 69, 248, 175, 320, 112, 39, 261, 191, 353, 82, 216, 143, 307, 234, 57, 301, 168, 89, 250, 122, 277, 36, 199, 325, 147, 264, 109, 292, 60, 226, 151, 83, 318, 241, 173, 103, 335, 74, 217, 298, 129, 258, 44, 185, 321, 77, 266, 139, 212, 349, 96, 53, 280, 163, 231, 108, 67, 289, 154, 345, 91, 219, 132, 302, 37, 252, 178, 84, 315, 247, 170, 106, 290, 61, 227, 144, 269, 38, 200, 323, 87, 153, 268, 72, 214, 342, 118, 281, 46, 95, 229, 166, 304, 79, 262, 189, 63, 297, 130, 248, 175, 43, 220, 338, 99, 54, 282, 159, 236, 113, 326, 81, 194, 310, 69, 251, 137, 286, 56, 224, 162, 308, 89, 141, 265, 115, 345, 41, 201, 322, 76, 233, 148, 287, 102, 38, 270, 180, 97, 52, 218, 151, 319, 74, 257, 127, 303, 61, 207, 169, 330, 85, 242, 111, 276, 45, 260, 128, 293, 66, 185, 239, 104, 328, 77, 213, 354, 140, 269, 92, 229, 59, 178, 306, 83, 249, 33, 198, 312]\n```',
        expected_count: 218,
      },
      {
        text: '```json\n[47, 203, 89, 312, 156, 28, 341, 95, 267, 134, 19, 298, 73, 188, 251, 12, 167, 334, 44, 209, 121, 286, 55, 172, 9, 315, 238, 66, 148, 291, 103, 227, 76, 1, 194, 35, 257, 118, 352, 82, 201, 142, 268, 21, 87, 333, 176, 64, 245, 114, 38, 296, 159, 220, 7, 274, 50, 137, 308, 92, 180, 25, 261, 130, 43, 355, 211, 68, 169, 97, 16, 239, 110, 275, 58, 191, 77, 347, 13, 232, 99, 140, 270, 51, 184, 61, 305, 128, 222, 41, 162, 39, 287, 105, 198, 27, 256, 72, 144, 318, 84, 3, 217, 145, 278, 32, 247, 119, 337, 173, 208, 46, 263, 85, 101, 6, 330, 186, 53, 265, 124, 214, 67, 94, 237, 147, 22, 281, 74, 310, 132, 18, 289, 157, 36, 242, 90, 175, 29, 251, 108, 193, 63, 350, 116, 344, 44, 200, 125, 269, 86, 20, 245, 170, 62, 104, 296, 153, 234, 41, 11, 177, 300, 135, 219, 75, 30, 248, 122, 354, 91, 165, 215, 68, 55, 139, 283, 112, 189, 23, 336, 70, 252, 140, 8, 224, 182, 60, 195, 33, 276, 151, 311, 98, 17, 264, 129, 79, 206, 38, 163, 293, 115, 272, 51, 180, 24, 109, 349, 142, 52, 221, 88, 314]\n```',
        expected_count: 239,
      },
    ]
    const scored = analyzeSharedOutputs(haikuOutputs, bank, detector)
    expect(scored.decision).toBeUndefined()
    expect(scored.probability_status).toBe('reference_calibrated')
    expect(scored.prediction).toBe('claude-haiku-4.5')
    expect(scored.results[0].score).toBeCloseTo(6.473371632124447, 5)
    expect(scored.results[0].probability).toBeCloseTo(0.9999999992703708, 6)
  })
})
