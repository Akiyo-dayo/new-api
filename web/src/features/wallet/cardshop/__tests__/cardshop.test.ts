import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '../api'
import { resolveShopToken, SITE } from '../config'

function jsonResponse(payload: unknown, status = 200): Response {
  return new Response(JSON.stringify(payload), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('cardshop config & api resilience', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('resolves shop token dynamically from catfk TopUpLink with fallback', () => {
    expect(SITE.shopToken).toBe('akiyo')
    expect(resolveShopToken('https://catfk.com/shop/akiyo')).toBe('akiyo')
    expect(resolveShopToken('https://catfk.com/shop/customShop/?from=site')).toBe('customShop')
    expect(resolveShopToken('https://www.catfk.com/shop/New_Token-2')).toBe('New_Token-2')
    expect(resolveShopToken('https://example.com/shop/other')).toBe('akiyo')
    expect(resolveShopToken('')).toBe('akiyo')
    expect(resolveShopToken(undefined)).toBe('akiyo')
  })

  it('prefers direct catfk API for stateless calls and passes custom shopToken', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      jsonResponse({ code: 1, msg: 'success', data: [{ id: 7593, name: '星炬学院 - 中转站' }] })
    )

    const cats = await api.categoryList('customTok')
    expect(cats).toHaveLength(1)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0]?.[0]).toBe('https://catfk.com/shopApi/Shop/categoryList')
    expect(JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))).toEqual({
      token: 'customTok',
      goods_type: 'card',
    })
    expect(fetchMock.mock.calls[0]?.[1]?.credentials).toBe('omit')
  })

  it('falls back to /fk-api and retries once on transient 502 for read-only calls', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockResolvedValueOnce(new Response('', { status: 502 }))
      .mockResolvedValueOnce(
        jsonResponse({ code: 1, msg: 'success', data: [{ id: 7593, name: '星炬学院 - 中转站' }] })
      )

    const cats = await api.categoryList('akiyo')
    expect(cats[0]?.id).toBe(7593)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(fetchMock.mock.calls[0]?.[0]).toBe('https://catfk.com/shopApi/Shop/categoryList')
    expect(fetchMock.mock.calls[1]?.[0]).toBe('/fk-api/Shop/categoryList')
    expect(fetchMock.mock.calls[2]?.[0]).toBe('/fk-api/Shop/categoryList')
  })

  it('falls back to /fk-api when direct endpoint returns non-JSON WAF HTML', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response('<html>WAF challenge</html>', { status: 200 }))
      .mockResolvedValueOnce(
        jsonResponse({ code: 1, msg: 'success', data: { list: [{ goods_key: '60uv26', name: '星炬学院 1学分' }] } })
      )

    const data = await api.goodsList(7593, 1, 'akiyo')
    expect(data.list[0]?.goods_key).toBe('60uv26')
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock.mock.calls[1]?.[0]).toBe('/fk-api/Shop/goodsList')
  })

  it('does not duplicate Pay/order when direct request already received HTTP 500', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response('Internal Server Error', { status: 500 }))

    await expect(
      api.payOrder({
        goods_key: '60uv26',
        quantity: 1,
        coupon_code: '',
        channel_id: 1,
        contact: 'test@example.com',
      })
    ).rejects.toThrow('HTTP 500')
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('falls back Pay/order to /fk-api only when direct fetch fails before reaching server', async () => {
    const fetchMock = vi
      .spyOn(globalThis, 'fetch')
      .mockRejectedValueOnce(new TypeError('CORS blocked'))
      .mockResolvedValueOnce(
        jsonResponse({ code: 1, msg: 'success', data: { total_amount: 1, trade_no: 'T123', payurl: 'https://pay' } })
      )

    const res = await api.payOrder({
      goods_key: '60uv26',
      quantity: 1,
      coupon_code: '',
      channel_id: 1,
      contact: 'test@example.com',
    })
    expect(res.trade_no).toBe('T123')
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock.mock.calls[0]?.[0]).toBe('https://catfk.com/shopApi/Pay/order')
    expect(fetchMock.mock.calls[1]?.[0]).toBe('/fk-api/Pay/order')
  })

  it('keeps captchaStart strictly on /fk-api proxy and rewrites captcha URLs', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      jsonResponse({
        code: 1,
        msg: 'success',
        data: {
          img_url: 'https://catfk.com/shopApi/common/captchaImg.html?key=abc',
          check_url: 'https://catfk.com/shopApi/common/captchaCheck.html?key=def',
          ip: '51.81.175.62',
        },
      })
    )

    const cap = await api.captchaStart()
    expect(fetchMock.mock.calls[0]?.[0]).toBe('/fk-api/Common/captchaStart')
    expect(cap.img_url).toBe('/fk-api/common/captchaImg.html?key=abc')
    expect(cap.check_url).toBe('/fk-api/common/captchaCheck.html?key=def')
  })
})
