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
import { NAI_DEFAULT_STEPS } from './nai-facts'
import type { StudioForm } from './requests'

/** NovelAI sizes inside the Opus free generation (at most 1 MP). */
export const NAI_SIZE_PRESETS = [
  { label: 'Portrait', width: 832, height: 1216 },
  { label: 'Landscape', width: 1216, height: 832 },
  { label: 'Square', width: 1024, height: 1024 },
] as const

/** Samplers the adapter accepts (novelai-python Sampler values). */
export const NAI_SAMPLERS = [
  'k_euler_ancestral',
  'k_euler',
  'k_dpmpp_2s_ancestral',
  'k_dpmpp_2m_sde',
  'k_dpmpp_2m',
  'k_dpmpp_sde',
] as const

export const NAI_MAX_SIDE = 2048
export const NAI_MAX_STEPS = 50
export const NAI_MAX_IMAGES = 4
export const NAI_MAX_REFS = 4

export const GPT_SIZES = ['', '1024x1024', '1024x1536', '1536x1024'] as const

/** Uploaded inputs are sent inline; keep them well under the 32 MB body cap. */
export const MAX_INPUT_IMAGE_BYTES = 8 * 1024 * 1024

export const DEFAULT_STUDIO_FORM: StudioForm = {
  model: '',
  group: '',
  prompt: '',
  negativePrompt: '',
  width: 832,
  height: 1216,
  steps: NAI_DEFAULT_STEPS,
  scale: 5,
  sampler: 'k_euler_ancestral',
  seed: '',
  count: 1,
  naiMode: 'txt2img',
  strength: 0.7,
  noise: 0,
  gptSize: '',
}
