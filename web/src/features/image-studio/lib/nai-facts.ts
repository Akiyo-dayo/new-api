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

/**
 * NovelAI request facts, the same numbers the gateway bills with.
 *
 * This mirrors `computeNAIFacts` in relay/helper/nai_billing_facts.go so the
 * studio can show the price a request will be charged before it is sent.
 * Keep the two in step: the tests use the Go test vectors.
 */
export type NaiFacts = {
  width: number
  height: number
  pixels: number
  steps: number
  refs: number
  vibes: number
  free: boolean
  units: number
  anlas_v4: number
  anlas_v5: number
}

export const NAI_FREE_PIXELS = 1048576
export const NAI_FREE_STEPS = 28
export const NAI_DEFAULT_STEPS = 23
const NAI_REF_ANLAS = 5
const NAI_MAX_SIDE = 1 << 16

type JsonObject = Record<string, unknown>

function asObject(value: unknown): JsonObject {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as JsonObject)
    : {}
}

/** A positive whole number, given as a JSON number or a numeric string. */
function naiInt(value: unknown): number {
  let number: number
  if (typeof value === 'number') {
    number = value
  } else if (typeof value === 'string' && value.trim() !== '') {
    number = Number(value.trim())
  } else {
    return 0
  }
  if (
    !Number.isFinite(number) ||
    number <= 0 ||
    !Number.isInteger(number) ||
    number > NAI_MAX_SIDE
  ) {
    return 0
  }
  return number
}

/** Images in a list, or one for a single object or non-empty string. */
function naiCount(value: unknown): number {
  if (Array.isArray(value)) {
    return value.filter((item) => item !== null && item !== undefined).length
  }
  if (value && typeof value === 'object') return 1
  if (typeof value === 'string' && value.trim() !== '') return 1
  return 0
}

/** "WIDTHxHEIGHT"; "auto", "" and anything malformed give null. */
export function parseNaiSize(value: unknown): [number, number] | null {
  if (typeof value !== 'string') return null
  const parts = value.trim().toLowerCase().split('x')
  if (parts.length !== 2) return null
  const [width, height] = parts.map((part) => {
    const text = part.trim()
    return /^[+-]?\d+$/.test(text) ? Number(text) : Number.NaN
  })
  if (
    !Number.isInteger(width) ||
    !Number.isInteger(height) ||
    width <= 0 ||
    height <= 0 ||
    width > NAI_MAX_SIDE ||
    height > NAI_MAX_SIDE
  ) {
    return null
  }
  return [width, height]
}

export function computeNaiFacts(body: unknown): NaiFacts {
  const root = asObject(body)
  const parameters = asObject(root.parameters)
  const extraFields = asObject(root.extra_fields)

  let width = 0
  let height = 0
  const size = parseNaiSize(root.size)
  if (size) [width, height] = size
  const paramWidth = naiInt(parameters.width)
  const paramHeight = naiInt(parameters.height)
  if (
    paramWidth > 0 &&
    paramHeight > 0 &&
    paramWidth * paramHeight > width * height
  ) {
    width = paramWidth
    height = paramHeight
  }
  const pixels = width * height || NAI_FREE_PIXELS

  let steps = 0
  let refs = 0
  let vibes = 0
  for (const place of [parameters, extraFields, root]) {
    steps = Math.max(steps, naiInt(place.steps))
    refs +=
      naiCount(place.character_reference) +
      naiCount(place.director_reference_images)
    vibes +=
      naiCount(place.vibe_transfer) + naiCount(place.reference_image_multiple)
  }
  if (steps === 0) steps = NAI_DEFAULT_STEPS

  const units = Math.ceil(
    2.951823174884865e-6 * pixels + 5.753298233447344e-7 * pixels * steps
  )
  const free = pixels <= NAI_FREE_PIXELS && steps <= NAI_FREE_STEPS
  const refAnlas = NAI_REF_ANLAS * refs
  const anlasV4 = refAnlas + (free ? 0 : Math.max(units, 2))
  const anlasV5 =
    refAnlas + (!free || refs > 0 ? Math.max(Math.ceil(units * 1.5), 2) : 0)

  return {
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
  }
}
