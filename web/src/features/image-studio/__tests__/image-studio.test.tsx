import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
} from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { useSidebarConfig } from '@/hooks/use-sidebar-config'
import { useSidebarData } from '@/hooks/use-sidebar-data'
import { useAuthStore } from '@/stores/auth-store'

import { ImageStudio } from '..'

const V5_EXPR =
  '((param("nai.anlas_v5") ?? 0) <= 0 ? tier("free", fixed(0.03)) : tier("anlas", fixed((param("nai.anlas_v5") ?? 0) * 0.0045))) * image_count'

const saveAsset = vi.fn()
vi.mock('@/features/playground/lib/storage/assets', () => ({
  saveAsset: (...args: unknown[]) => saveAsset(...args),
  loadAsset: vi.fn(async () => undefined),
  deleteAsset: vi.fn(async () => undefined),
  blobDataURL: vi.fn(async () => 'data:image/png;base64,AAAA'),
}))
vi.mock('@/lib/api', () => ({
  getFreshAuthHeaders: async () => ({
    Authorization: 'Bearer session-test',
    'Content-Type': 'application/json',
  }),
}))
vi.mock('@/features/pricing/api', () => ({
  getPricing: async () => ({
    success: true,
    data: [
      {
        model_name: 'nai-diffusion-5-full',
        quota_type: 1,
        billing_mode: 'tiered_expr',
        billing_expr: V5_EXPR,
        enable_groups: ['按次分组', 'NovelAI-下游'],
      },
      {
        model_name: 'nai-diffusion-5-full-inpainting',
        quota_type: 1,
        enable_groups: ['按次分组'],
      },
      {
        model_name: 'gpt-image-2@浅夜-Codex',
        quota_type: 1,
        billing_mode: 'tiered_expr',
        billing_expr: 'tier("base", fixed(0.05))',
        enable_groups: ['按次分组'],
      },
      {
        model_name: 'gemini-nano-banana-2.1@浅夜-AIS',
        quota_type: 1,
        billing_mode: 'tiered_expr',
        billing_expr: 'tier("base", fixed(0.015))',
        enable_groups: ['按次分组'],
      },
      {
        model_name: 'gemini-3.8-flash@浅夜-AIS',
        quota_type: 1,
        enable_groups: ['按次分组'],
      },
    ],
    group_ratio: { 按次分组: 1, 'NovelAI-下游': 1 },
    usable_group: { 按次分组: '', 'NovelAI-下游': '' },
  }),
}))

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function showStudio() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ImageStudio />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  localStorage.clear()
  saveAsset.mockReset()
  useAuthStore.getState().auth.setUser({ id: 7, username: 'artist', role: 1 })
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  useAuthStore.getState().auth.reset()
})

describe('image studio', () => {
  it('lists only the image models the user can draw with', async () => {
    showStudio()
    const select = await screen.findByLabelText('Model')
    await waitFor(() =>
      expect(
        [...(select as HTMLSelectElement).options].map((option) => option.value)
      ).toEqual([
        'nai-diffusion-5-full',
        'gpt-image-2@浅夜-Codex',
        'gemini-nano-banana-2.1@浅夜-AIS',
      ])
    )
  })

  it('shows the gateway price and sends a billable NovelAI request', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(jsonResponse({ data: [{ b64_json: 'iVBORw0KGgo=' }] }))
    vi.stubGlobal('fetch', fetchMock)
    showStudio()
    await screen.findByText(/No Anlas/)

    fireEvent.change(screen.getByLabelText('Width'), {
      target: { value: '1536' },
    })
    fireEvent.change(screen.getByLabelText('Height'), {
      target: { value: '2048' },
    })
    await screen.findByText(/77 Anlas per image/)
    fireEvent.click(screen.getByRole('button', { name: /^Portrait/ }))
    await screen.findByText(/No Anlas/)

    fireEvent.change(screen.getByLabelText('Image prompt'), {
      target: { value: '1girl, night city' },
    })
    fireEvent.change(screen.getByLabelText('Steps'), {
      target: { value: '28' },
    })
    fireEvent.click(screen.getByRole('button', { name: /^Generate$/ }))

    await waitFor(() => expect(saveAsset).toHaveBeenCalledOnce())
    expect(fetchMock).toHaveBeenCalledOnce()
    const [path, init] = fetchMock.mock.calls[0]
    expect(path).toBe('/pg/images/generations')
    expect(init.headers).toMatchObject({
      Authorization: 'Bearer session-test',
      'Content-Type': 'application/json',
    })
    expect(JSON.parse(init.body)).toMatchObject({
      model: 'nai-diffusion-5-full',
      group: '按次分组',
      prompt: '1girl, night city',
      n: 1,
      size: '832x1216',
      parameters: { steps: 28, scale: 5, sampler: 'k_euler_ancestral' },
    })
    expect(await screen.findByText('Latest result')).toBeInTheDocument()
    expect(screen.getByText('History (1)')).toBeInTheDocument()
    const stored = JSON.parse(
      localStorage.getItem('image-studio:history:7') ?? '[]'
    )
    expect(stored).toHaveLength(1)
    expect(stored[0]).toMatchObject({
      model: 'nai-diffusion-5-full',
      prompt: '1girl, night city',
    })
  })

  it('shows the upstream error verbatim', async () => {
    const raw = {
      error: {
        message:
          '此请求需要消耗积分（尺寸超过 1MP），号池积分不足 (request id: abc)',
        type: 'upstream_error',
        code: 'insufficient_quota',
      },
    }
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(jsonResponse(raw, 402)))
    showStudio()
    await screen.findByText(/No Anlas/)
    fireEvent.change(screen.getByLabelText('Image prompt'), {
      target: { value: 'x' },
    })
    fireEvent.click(screen.getByRole('button', { name: /^Generate$/ }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('HTTP 402')
    expect(alert).toHaveTextContent(raw.error.message)
    expect(alert).toHaveTextContent('insufficient_quota')
    expect(saveAsset).not.toHaveBeenCalled()
  })

  it('sends Gemini image models through chat completions', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      jsonResponse({
        choices: [
          {
            message: {
              content: '![image](data:image/png;base64,iVBORw0KGgo=)',
            },
          },
        ],
      })
    )
    vi.stubGlobal('fetch', fetchMock)
    showStudio()
    const select = await screen.findByLabelText('Model')
    await waitFor(() =>
      expect((select as HTMLSelectElement).options.length).toBe(3)
    )
    fireEvent.change(select, {
      target: { value: 'gemini-nano-banana-2.1@浅夜-AIS' },
    })
    fireEvent.change(screen.getByLabelText('Image prompt'), {
      target: { value: 'a red fox' },
    })
    fireEvent.click(screen.getByRole('button', { name: /^Generate$/ }))
    await waitFor(() => expect(saveAsset).toHaveBeenCalledOnce())
    const [path, init] = fetchMock.mock.calls[0]
    expect(path).toBe('/pg/chat/completions')
    expect(JSON.parse(init.body)).toEqual({
      model: 'gemini-nano-banana-2.1@浅夜-AIS',
      group: '按次分组',
      stream: false,
      messages: [{ role: 'user', content: 'a red fox' }],
    })
  })
})

describe('image studio sidebar entry', () => {
  function chatItems(admin: object) {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    client.setQueryData(['status'], {
      SidebarModulesAdmin: JSON.stringify(admin),
    })
    function Wrapper(props: { children: ReactNode }) {
      return (
        <QueryClientProvider client={client}>
          {props.children}
        </QueryClientProvider>
      )
    }
    const { result } = renderHook(
      () => useSidebarConfig(useSidebarData().navGroups),
      { wrapper: Wrapper }
    )
    return (
      result.current.find((group) => group.id === 'chat')?.items ?? []
    ).map((item) => item.url ?? item.title)
  }

  it('sits next to the playground and follows its switch', () => {
    expect(chatItems({ chat: { enabled: true, playground: true } })).toContain(
      '/image-studio'
    )
    expect(
      chatItems({ chat: { enabled: true, playground: false } })
    ).not.toContain('/image-studio')
  })
})
