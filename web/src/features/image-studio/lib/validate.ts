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
import type { StudioKind } from './catalog'
import {
  DEFAULT_STUDIO_FORM,
  GPT_SIZES,
  NAI_MAX_IMAGES,
  NAI_MAX_REFS,
  NAI_MAX_SIDE,
  NAI_MAX_STEPS,
  NAI_SAMPLERS,
} from './constants'
import type { StudioForm, StudioInputs } from './requests'

/**
 * The first problem with the form, as an i18n key, or null when it can be
 * sent. Out-of-range values are refused here rather than clamped: the
 * provider would refuse them too, and silently changing a size or step count
 * would change the price.
 */
export function validateStudioForm(
  kind: StudioKind,
  form: StudioForm,
  inputs: StudioInputs
): string | null {
  if (!form.model) return 'Select a model'
  if (!form.group) return 'Select a group'
  if (!form.prompt.trim()) return 'Enter a prompt'
  if (kind !== 'nai') return null
  for (const side of [form.width, form.height]) {
    if (!Number.isInteger(side) || side < 64 || side > NAI_MAX_SIDE) {
      return 'Width and height must be between 64 and 2048'
    }
    if (side % 64 !== 0) return 'Width and height must be multiples of 64'
  }
  if (
    !Number.isInteger(form.steps) ||
    form.steps < 1 ||
    form.steps > NAI_MAX_STEPS
  ) {
    return 'Steps must be a whole number from 1 to 50'
  }
  if (!(form.scale >= 0 && form.scale <= 10)) {
    return 'Prompt guidance must be between 0 and 10'
  }
  if (
    !Number.isInteger(form.count) ||
    form.count < 1 ||
    form.count > NAI_MAX_IMAGES
  ) {
    return 'Image count must be from 1 to 4'
  }
  if (form.seed.trim() !== '') {
    const seed = Number(form.seed)
    if (!Number.isInteger(seed) || seed < 0 || seed > 4294967288) {
      return 'Seed must be a whole number from 0 to 4294967288'
    }
  }
  if (form.naiMode === 'img2img') {
    if (!inputs.sourceImage) return 'Select a source image'
    if (!(form.strength >= 0.01 && form.strength <= 0.99)) {
      return 'Strength must be between 0.01 and 0.99'
    }
    if (!(form.noise >= 0 && form.noise <= 0.99)) {
      return 'Noise must be between 0 and 0.99'
    }
  } else if (inputs.characterRefs.length > NAI_MAX_REFS) {
    return 'Use at most 4 reference images'
  }
  return null
}

/** A stored form merged over the defaults, dropping values of the wrong type. */
export function restoreStudioForm(
  stored: Partial<StudioForm> | null | undefined
): StudioForm {
  const form: StudioForm = { ...DEFAULT_STUDIO_FORM }
  if (!stored) return form
  for (const key of Object.keys(DEFAULT_STUDIO_FORM) as (keyof StudioForm)[]) {
    const value = stored[key]
    if (typeof value === typeof DEFAULT_STUDIO_FORM[key]) {
      ;(form as Record<string, unknown>)[key] = value
    }
  }
  if (form.naiMode !== 'img2img') form.naiMode = 'txt2img'
  if (!(NAI_SAMPLERS as readonly string[]).includes(form.sampler)) {
    form.sampler = DEFAULT_STUDIO_FORM.sampler
  }
  if (!(GPT_SIZES as readonly string[]).includes(form.gptSize)) {
    form.gptSize = ''
  }
  return form
}
