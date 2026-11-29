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
import { t } from 'i18next'

import { getFreshAuthHeaders } from '@/lib/api'

import type { StudioKind } from './catalog'

/**
 * The studio only talks to the dashboard playground relay (/pg/*). Those
 * routes authenticate the signed-in session, bill the user's own wallet at
 * the chosen group's price, and run the normal relay pipeline; no API key or
 * channel key ever reaches the browser.
 */
export type StudioPath =
  | '/pg/images/generations'
  | '/pg/images/edits'
  | '/pg/chat/completions'

const STUDIO_PATHS = new Set<string>([
  '/pg/images/generations',
  '/pg/images/edits',
  '/pg/chat/completions',
])

export type CharacterReference = {
  /** Client-side identity only; never sent. */
  id: string
  image: string
  description: 'character&style' | 'character' | 'style'
  strength: number
}

export type StudioForm = {
  model: string
  group: string
  prompt: string
  negativePrompt: string
  /** NovelAI: requests always carry an explicit size so the price is exact. */
  width: number
  height: number
  steps: number
  scale: number
  sampler: string
  /** Empty means random. */
  seed: string
  count: number
  naiMode: 'txt2img' | 'img2img'
  strength: number
  noise: number
  /** GPT image size; empty means the provider default. */
  gptSize: string
}

export type StudioInputs = {
  /** NovelAI img2img source, GPT edit source or Gemini reference (data URL). */
  sourceImage?: string
  sourceFile?: File
  characterRefs: CharacterReference[]
}

export type StudioRequest = {
  path: StudioPath
  body: Record<string, unknown> | FormData
  /** The JSON facts the gateway bills from (for the price estimate). */
  billingBody: Record<string, unknown>
  imageCount: number
}

export function buildStudioRequest(
  kind: StudioKind,
  form: StudioForm,
  inputs: StudioInputs
): StudioRequest {
  const prompt = form.prompt.trim()
  if (kind === 'nai') {
    const parameters: Record<string, unknown> = {
      steps: form.steps,
      scale: form.scale,
      sampler: form.sampler,
    }
    const seed = Number(form.seed)
    if (form.seed.trim() !== '' && Number.isInteger(seed) && seed > 0) {
      parameters.seed = seed
    }
    if (form.negativePrompt.trim()) {
      parameters.negative_prompt = form.negativePrompt.trim()
    }
    const body: Record<string, unknown> = {
      model: form.model,
      group: form.group,
      prompt,
      n: form.count,
      // Top-level size only: width/height inside parameters would switch the
      // adapter to the native request format.
      size: `${form.width}x${form.height}`,
      response_format: 'b64_json',
      parameters,
    }
    if (form.naiMode === 'img2img' && inputs.sourceImage) {
      body.image = inputs.sourceImage
      parameters.strength = form.strength
      parameters.noise = form.noise
    } else if (inputs.characterRefs.length > 0) {
      // The gateway counts references only in parameters.character_reference.
      parameters.character_reference = inputs.characterRefs.map((ref) => ({
        image: ref.image,
        description: ref.description,
        strength: ref.strength,
      }))
    }
    return {
      path: '/pg/images/generations',
      body,
      billingBody: body,
      imageCount: form.count,
    }
  }
  if (kind === 'gpt') {
    const billingBody: Record<string, unknown> = {
      model: form.model,
      group: form.group,
      prompt,
      n: 1,
      ...(form.gptSize ? { size: form.gptSize } : {}),
    }
    if (inputs.sourceFile) {
      const body = new FormData()
      body.set('model', form.model)
      body.set('group', form.group)
      body.set('prompt', prompt)
      body.set('n', '1')
      if (form.gptSize) body.set('size', form.gptSize)
      body.set('image', inputs.sourceFile)
      return { path: '/pg/images/edits', body, billingBody, imageCount: 1 }
    }
    return {
      path: '/pg/images/generations',
      body: billingBody,
      billingBody,
      imageCount: 1,
    }
  }
  const content = inputs.sourceImage
    ? [
        { type: 'text', text: prompt },
        { type: 'image_url', image_url: { url: inputs.sourceImage } },
      ]
    : prompt
  const body = {
    model: form.model,
    group: form.group,
    stream: false,
    messages: [{ role: 'user', content }],
  }
  return {
    path: '/pg/chat/completions',
    body,
    billingBody: body,
    imageCount: 1,
  }
}

/** A failed call, with the gateway's (or upstream's) reply kept verbatim. */
export class StudioRequestError extends Error {
  readonly status: number
  readonly raw: string

  constructor(status: number, raw: string, message?: string) {
    super(message ?? studioErrorMessage(status, raw))
    this.name = 'StudioRequestError'
    this.status = status
    this.raw = raw
  }
}

/** The error message the gateway relays, or the raw text when it is not JSON. */
export function studioErrorMessage(status: number, raw: string): string {
  try {
    const parsed = JSON.parse(raw) as {
      error?: { message?: unknown } | string
      message?: unknown
    }
    const nested =
      typeof parsed.error === 'string' ? parsed.error : parsed.error?.message
    const message = nested ?? parsed.message
    if (typeof message === 'string' && message.trim()) return message
  } catch {
    // not JSON: fall through to the raw text
  }
  const text = raw.trim()
  return text ? text.slice(0, 2000) : `HTTP ${status}`
}

export async function sendStudioRequest(
  request: Pick<StudioRequest, 'path' | 'body'>,
  signal?: AbortSignal
): Promise<unknown> {
  if (!STUDIO_PATHS.has(request.path)) {
    throw new Error(t('Invalid image studio endpoint'))
  }
  const headers = await getFreshAuthHeaders()
  if (signal?.aborted) throw new DOMException('Aborted', 'AbortError')
  const multipart = request.body instanceof FormData
  const requestHeaders: Record<string, string> = { ...headers }
  delete requestHeaders['Content-Type']
  if (!multipart) requestHeaders['Content-Type'] = 'application/json'
  const response = await fetch(request.path, {
    method: 'POST',
    headers: requestHeaders,
    body: multipart ? (request.body as FormData) : JSON.stringify(request.body),
    signal,
  })
  const raw = await response.text()
  if (!response.ok) throw new StudioRequestError(response.status, raw)
  try {
    return JSON.parse(raw)
  } catch {
    throw new StudioRequestError(
      response.status,
      raw,
      t('The provider returned a response that is not JSON')
    )
  }
}

export type StudioImage = { b64?: string; url?: string; mime: string }

export function guessImageMime(b64: string): string {
  if (b64.startsWith('/9j/')) return 'image/jpeg'
  if (b64.startsWith('UklGR')) return 'image/webp'
  if (b64.startsWith('R0lGOD')) return 'image/gif'
  return 'image/png'
}

function imageFromUrl(url: string): StudioImage | null {
  const data = /^data:(image\/[\w.+-]+);base64,([A-Za-z0-9+/=\s]+)$/.exec(url)
  if (data) return { b64: data[2].replaceAll(/\s/g, ''), mime: data[1] }
  if (/^https?:\/\//i.test(url)) return { url, mime: 'image/png' }
  return null
}

const MARKDOWN_IMAGE = /!\[[^\]]*\]\(\s*([^)\s]+)\s*\)/g
const BARE_DATA_IMAGE = /data:image\/[\w.+-]+;base64,[A-Za-z0-9+/=]+/g

/** Images (and any text) in an images response or a chat completion. */
export function extractStudioImages(
  kind: StudioKind,
  json: unknown
): { images: StudioImage[]; text: string } {
  const images: StudioImage[] = []
  const texts: string[] = []
  const root = (json ?? {}) as Record<string, unknown>
  if (kind !== 'gemini') {
    const data = Array.isArray(root.data) ? root.data : [root.data]
    for (const entry of data) {
      if (!entry || typeof entry !== 'object') continue
      const item = entry as { b64_json?: unknown; url?: unknown }
      if (typeof item.b64_json === 'string' && item.b64_json) {
        images.push({ b64: item.b64_json, mime: guessImageMime(item.b64_json) })
      } else if (typeof item.url === 'string') {
        const image = imageFromUrl(item.url)
        if (image) images.push(image)
      }
    }
    return { images, text: '' }
  }

  const choices = Array.isArray(root.choices) ? root.choices : []
  const message = ((choices[0] as { message?: unknown } | undefined)?.message ??
    {}) as { content?: unknown; images?: unknown }
  const addUrl = (url: unknown) => {
    if (typeof url !== 'string') return
    const image = imageFromUrl(url)
    if (image) images.push(image)
  }
  const readText = (text: string) => {
    let rest = text
    let found = false
    for (const match of text.matchAll(MARKDOWN_IMAGE)) {
      addUrl(match[1])
      found = true
    }
    rest = rest.replace(MARKDOWN_IMAGE, '')
    if (!found) {
      for (const match of text.matchAll(BARE_DATA_IMAGE)) addUrl(match[0])
      rest = rest.replace(BARE_DATA_IMAGE, '')
    }
    if (rest.trim()) texts.push(rest.trim())
  }
  if (typeof message.content === 'string') {
    readText(message.content)
  } else if (Array.isArray(message.content)) {
    for (const part of message.content) {
      if (!part || typeof part !== 'object') continue
      const value = part as {
        type?: unknown
        text?: unknown
        image_url?: { url?: unknown } | string
      }
      if (typeof value.text === 'string') readText(value.text)
      const url =
        typeof value.image_url === 'string'
          ? value.image_url
          : value.image_url?.url
      addUrl(url)
    }
  }
  if (Array.isArray(message.images)) {
    for (const entry of message.images) {
      const value = (entry ?? {}) as {
        image_url?: { url?: unknown } | string
        url?: unknown
      }
      addUrl(
        typeof value.image_url === 'string'
          ? value.image_url
          : (value.image_url?.url ?? value.url)
      )
    }
  }
  return { images, text: texts.join('\n\n') }
}

export function base64Blob(b64: string, mime: string): Blob {
  const binary = atob(b64)
  const bytes = new Uint8Array(binary.length)
  for (let index = 0; index < binary.length; index++) {
    bytes[index] = binary.charCodeAt(index)
  }
  return new Blob([bytes], { type: mime })
}
