import { describe, expect, it } from 'vitest'

import { DEFAULT_STUDIO_FORM } from '../constants'
import { computeNaiFacts } from '../nai-facts'
import {
  buildStudioRequest,
  extractStudioImages,
  studioErrorMessage,
  StudioRequestError,
  type StudioForm,
} from '../requests'
import { restoreStudioForm, validateStudioForm } from '../validate'

const form: StudioForm = {
  ...DEFAULT_STUDIO_FORM,
  model: 'nai-diffusion-5-full',
  group: '按次分组',
  prompt: '  1girl, city at night ',
}

describe('buildStudioRequest', () => {
  it('sends NovelAI settings where the gateway bills them', () => {
    const request = buildStudioRequest(
      'nai',
      {
        ...form,
        width: 1024,
        height: 1536,
        steps: 40,
        seed: '42',
        negativePrompt: 'lowres',
        count: 2,
      },
      { characterRefs: [] }
    )
    expect(request.path).toBe('/pg/images/generations')
    expect(request.imageCount).toBe(2)
    expect(request.body).toEqual({
      model: 'nai-diffusion-5-full',
      group: '按次分组',
      prompt: '1girl, city at night',
      n: 2,
      size: '1024x1536',
      response_format: 'b64_json',
      parameters: {
        steps: 40,
        scale: 5,
        sampler: 'k_euler_ancestral',
        seed: 42,
        negative_prompt: 'lowres',
      },
    })
    // Width/height stay out of parameters (they switch the adapter to the
    // native format); the gateway still sees the size and steps.
    expect(computeNaiFacts(request.billingBody)).toMatchObject({
      pixels: 1024 * 1536,
      steps: 40,
      anlas_v5: 62,
    })
  })

  it('puts character references in parameters.character_reference', () => {
    const request = buildStudioRequest('nai', form, {
      characterRefs: [
        {
          id: 'r1',
          image: 'data:image/png;base64,AAAA',
          description: 'style',
          strength: 2,
        },
      ],
    })
    const body = request.body as { parameters: Record<string, unknown> }
    expect(body.parameters.character_reference).toEqual([
      {
        image: 'data:image/png;base64,AAAA',
        description: 'style',
        strength: 2,
      },
    ])
    expect(computeNaiFacts(request.billingBody).refs).toBe(1)
  })

  it('sends img2img as a top-level image without references', () => {
    const request = buildStudioRequest(
      'nai',
      { ...form, naiMode: 'img2img', strength: 0.5, noise: 0.1 },
      {
        sourceImage: 'data:image/png;base64,SRC',
        characterRefs: [
          {
            id: 'r1',
            image: 'data:image/png;base64,REF',
            description: 'style',
            strength: 1,
          },
        ],
      }
    )
    const body = request.body as Record<string, unknown> & {
      parameters: Record<string, unknown>
    }
    expect(body.image).toBe('data:image/png;base64,SRC')
    expect(body.parameters).toMatchObject({ strength: 0.5, noise: 0.1 })
    expect(body.parameters.character_reference).toBeUndefined()
  })

  it('sends GPT generations as JSON and edits as multipart', () => {
    const gptForm = { ...form, model: 'gpt-image-2', gptSize: '1024x1536' }
    const generation = buildStudioRequest('gpt', gptForm, { characterRefs: [] })
    expect(generation.path).toBe('/pg/images/generations')
    expect(generation.body).toEqual({
      model: 'gpt-image-2',
      group: '按次分组',
      prompt: '1girl, city at night',
      n: 1,
      size: '1024x1536',
    })

    const file = new File(['png'], 'a.png', { type: 'image/png' })
    const edit = buildStudioRequest('gpt', gptForm, {
      sourceImage: 'data:image/png;base64,cG5n',
      sourceFile: file,
      characterRefs: [],
    })
    expect(edit.path).toBe('/pg/images/edits')
    const body = edit.body as FormData
    expect(body.get('image')).toBeInstanceOf(File)
    expect(body.get('group')).toBe('按次分组')
    expect(body.get('size')).toBe('1024x1536')
  })

  it('sends Gemini image models as a chat completion', () => {
    const geminiForm = { ...form, model: 'gemini-3-pro-image' }
    expect(
      buildStudioRequest('gemini', geminiForm, { characterRefs: [] })
    ).toMatchObject({
      path: '/pg/chat/completions',
      body: {
        model: 'gemini-3-pro-image',
        group: '按次分组',
        stream: false,
        messages: [{ role: 'user', content: '1girl, city at night' }],
      },
    })
    const withImage = buildStudioRequest('gemini', geminiForm, {
      sourceImage: 'data:image/png;base64,AAAA',
      characterRefs: [],
    })
    expect(
      (withImage.body as { messages: { content: unknown }[] }).messages[0]
        .content
    ).toEqual([
      { type: 'text', text: '1girl, city at night' },
      { type: 'image_url', image_url: { url: 'data:image/png;base64,AAAA' } },
    ])
  })
})

describe('extractStudioImages', () => {
  it('reads b64 and links from an images response', () => {
    expect(
      extractStudioImages('nai', {
        data: [
          { b64_json: 'iVBORw0KGgo=' },
          { b64_json: '/9j/4AAQ' },
          { url: 'https://cdn.example/a.png' },
          { url: 'javascript:alert(1)' },
        ],
      }).images
    ).toEqual([
      { b64: 'iVBORw0KGgo=', mime: 'image/png' },
      { b64: '/9j/4AAQ', mime: 'image/jpeg' },
      { url: 'https://cdn.example/a.png', mime: 'image/png' },
    ])
  })

  it('reads markdown images and keeps the text of a chat reply', () => {
    const result = extractStudioImages('gemini', {
      choices: [
        {
          message: {
            content:
              'Here you go\n\n![image](data:image/jpeg;base64,/9j/AAAA)\n![b](https://x.example/b.webp)',
          },
        },
      ],
    })
    expect(result.images).toEqual([
      { b64: '/9j/AAAA', mime: 'image/jpeg' },
      { url: 'https://x.example/b.webp', mime: 'image/png' },
    ])
    expect(result.text).toBe('Here you go')
  })

  it('reads content parts, message.images and bare data URLs', () => {
    expect(
      extractStudioImages('gemini', {
        choices: [
          {
            message: {
              content: [
                { type: 'text', text: 'ok' },
                {
                  type: 'image_url',
                  image_url: { url: 'data:image/png;base64,QUJD' },
                },
              ],
              images: [{ image_url: { url: 'data:image/webp;base64,UklGR' } }],
            },
          },
        ],
      }).images
    ).toEqual([
      { b64: 'QUJD', mime: 'image/png' },
      { b64: 'UklGR', mime: 'image/webp' },
    ])
    expect(
      extractStudioImages('gemini', {
        choices: [{ message: { content: 'data:image/png;base64,QUJD' } }],
      })
    ).toEqual({ images: [{ b64: 'QUJD', mime: 'image/png' }], text: '' })
  })

  it('returns nothing for a text-only reply', () => {
    expect(
      extractStudioImages('gemini', {
        choices: [{ message: { content: 'I cannot draw that.' } }],
      })
    ).toEqual({ images: [], text: 'I cannot draw that.' })
  })
})

describe('errors', () => {
  it('shows the relayed message and keeps the raw reply', () => {
    const raw = JSON.stringify({
      error: {
        message: 'NovelAI 402: 积分不足',
        type: 'new_api_error',
        code: 'insufficient_quota',
      },
    })
    const error = new StudioRequestError(402, raw)
    expect(error.message).toBe('NovelAI 402: 积分不足')
    expect(error.status).toBe(402)
    expect(error.raw).toBe(raw)
    expect(studioErrorMessage(502, '<html>Bad gateway</html>')).toBe(
      '<html>Bad gateway</html>'
    )
    expect(studioErrorMessage(500, '')).toBe('HTTP 500')
    expect(studioErrorMessage(400, '{"message":"bad size"}')).toBe('bad size')
  })
})

describe('validateStudioForm', () => {
  const none = { characterRefs: [] }
  it('refuses NovelAI values the adapter would refuse instead of clamping', () => {
    expect(validateStudioForm('nai', form, none)).toBeNull()
    expect(validateStudioForm('nai', { ...form, prompt: ' ' }, none)).toBe(
      'Enter a prompt'
    )
    expect(validateStudioForm('nai', { ...form, width: 1000 }, none)).toBe(
      'Width and height must be multiples of 64'
    )
    expect(validateStudioForm('nai', { ...form, height: 4096 }, none)).toBe(
      'Width and height must be between 64 and 2048'
    )
    expect(validateStudioForm('nai', { ...form, steps: 51 }, none)).toBe(
      'Steps must be a whole number from 1 to 50'
    )
    expect(validateStudioForm('nai', { ...form, count: 5 }, none)).toBe(
      'Image count must be from 1 to 4'
    )
    expect(
      validateStudioForm('nai', { ...form, naiMode: 'img2img' }, none)
    ).toBe('Select a source image')
    expect(validateStudioForm('gpt', { ...form, width: 1000 }, none)).toBeNull()
  })

  it('restores a stored form over the defaults', () => {
    expect(
      restoreStudioForm({
        steps: 28,
        sampler: 'not-a-sampler',
        width: '1024' as unknown as number,
        naiMode: 'inpaint' as StudioForm['naiMode'],
      })
    ).toEqual({ ...DEFAULT_STUDIO_FORM, steps: 28 })
  })
})
