// 鲸商城PRO（catfk）店铺开放接口客户端
// 无状态商店/支付接口优先浏览器直连（平台已开放 CORS），网络或上游异常时自动回退同源代理 /fk-api；
// 验证码与查单接口因依赖同源 PHP 会话 Cookie，固定走同源代理 /fk-api。
import { SITE } from './config'
import { md5 } from './md5'

export interface ApiResp<T = unknown> {
  code: number
  msg: string
  data: T
}

export interface ShopInfo {
  nickname: string
  avatar: string
  description: string
  contact_qq?: string
  contact_wechat?: string
  contact_mobile?: string
  link_website?: string
  sell_count?: number
}

export interface Category {
  id: number
  name?: string
  title?: string
  category_name?: string
}

export interface Goods {
  goods_key: string
  name: string
  price?: number | string
  market_price?: number | string
  images?: string[] | string
  cover?: string
  image?: string
  stock?: number
  inventory?: number
  sales?: number
  sell_count?: number
  category?: { id: number; name?: string }
  extend?: {
    stock_count?: number
    show_stock_type?: number
    limit_count?: number
    query_password_status?: number
  }
}

export interface GoodsInfo extends Goods {
  description?: string
  contact_format?: unknown
  need_query_password?: number
  limit_count?: number
  user?: { token: string }
}

export interface Channel {
  id: number
  name?: string
  show_name?: string
  pay_name?: string
  channel_name?: string
  title?: string
  icon?: string
  paytype?: { name?: string; icon?: string }
}

export interface PriceInfo {
  original_amount?: number
  total_amount?: number
  sales_style?: unknown[]
}

export interface PayOrderResult {
  total_amount: number
  trade_no: string
  payurl?: string
}

export interface OrderItem {
  trade_no: string
  goods_name?: string
  name?: string
  total_amount?: number | string
  quantity?: number
  status?: number
  create_time?: number | string
  need_query_password?: number
  goods?: { goods_type?: string; name?: string }
  [k: string]: unknown
}

export interface CaptchaStart {
  img_url: string
  check_url: string
  ip: string
}

interface PostOptions {
  /** 优先浏览器直连 https://catfk.com/shopApi，失败自动回退同源 /fk-api */
  preferDirect?: boolean
  /** 仅用于幂等只读接口：允许在 502/503/504、网络异常或非 JSON 挑战页时自动回退并短退避重试一次 */
  retryable?: boolean
  /** 代理端彻底 502/503/504 或网络失败时，是否允许回退直连（用于无需强绑定 Cookie 的只读查单详情） */
  fallbackDirect?: boolean
}

type FetchOutcome<T> =
  | { ok: true; data: ApiResp<T> }
  | { ok: false; kind: 'network' | 'http' | 'parse'; status?: number }

const TRANSIENT_HTTP_STATUS = new Set([502, 503, 504])
const DIRECT_TIMEOUT_MS = 10_000
const PROXY_TIMEOUT_MS = 15_000
const RETRY_DELAY_MS = 400

/** 把接口返回的卡网绝对地址改写为同源代理路径（验证码图片/校验地址都需走代理带 Cookie） */
export function proxify(url: string): string {
  if (url.startsWith(SITE.directApiBase)) return SITE.apiBase + url.slice(SITE.directApiBase.length)
  return url
}

function toProxyUrl(path: string): string {
  if (path.startsWith('http')) return proxify(path)
  if (path.startsWith(SITE.apiBase)) return path
  return SITE.apiBase + path
}

function toDirectUrl(path: string): string | null {
  if (path.startsWith(SITE.directApiBase)) return path
  if (path.startsWith('http')) return null
  if (path.startsWith(SITE.apiBase)) return SITE.directApiBase + path.slice(SITE.apiBase.length)
  return SITE.directApiBase + path
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

async function fetchJsonOnce<T>(
  url: string,
  body: unknown,
  isDirect: boolean,
  timeoutMs: number
): Promise<FetchOutcome<T>> {
  const controller = typeof AbortController !== 'undefined' ? new AbortController() : undefined
  const timer = controller ? setTimeout(() => controller.abort(), timeoutMs) : undefined
  let res: Response
  try {
    res = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
      ...(isDirect ? { credentials: 'omit' as const } : {}),
      ...(controller ? { signal: controller.signal } : {}),
    })
  } catch {
    return { ok: false, kind: 'network' }
  } finally {
    if (timer !== undefined) clearTimeout(timer)
  }

  if (!res.ok) {
    return { ok: false, kind: 'http', status: res.status }
  }

  try {
    const text = await res.text()
    const parsed = JSON.parse(text) as ApiResp<T>
    if (!parsed || typeof parsed !== 'object' || typeof parsed.code !== 'number') {
      return { ok: false, kind: 'parse' }
    }
    return { ok: true, data: parsed }
  } catch {
    return { ok: false, kind: 'parse' }
  }
}

function formatFailure(outcome: Exclude<FetchOutcome<unknown>, { ok: true }>): Error {
  if (outcome.kind === 'http' && outcome.status !== undefined) {
    return new Error(`服务响应异常（HTTP ${outcome.status}），请稍后重试`)
  }
  if (outcome.kind === 'parse') {
    return new Error('服务返回格式异常，请稍后重试')
  }
  return new Error('无法连接商店服务，请稍后重试')
}

async function post<T>(path: string, body: unknown, opts: PostOptions = {}): Promise<ApiResp<T>> {
  const { preferDirect = false, retryable = false, fallbackDirect = false } = opts
  const proxyUrl = toProxyUrl(path)
  const directUrl = toDirectUrl(path)

  if (preferDirect && directUrl) {
    const directRes = await fetchJsonOnce<T>(directUrl, body, true, DIRECT_TIMEOUT_MS)
    if (directRes.ok) return directRes.data

    // 非幂等接口（如 Pay/order）仅在请求未到达上游（网络/CORS/超时）时回退代理，避免重复下单
    const canFallbackToProxy = retryable
      ? directRes.kind === 'network' ||
        directRes.kind === 'parse' ||
        (directRes.kind === 'http' &&
          directRes.status !== undefined &&
          TRANSIENT_HTTP_STATUS.has(directRes.status))
      : directRes.kind === 'network'

    if (!canFallbackToProxy) {
      throw formatFailure(directRes)
    }
  }

  let proxyRes = await fetchJsonOnce<T>(proxyUrl, body, false, PROXY_TIMEOUT_MS)
  if (proxyRes.ok) return proxyRes.data

  const shouldRetryProxy =
    retryable &&
    (proxyRes.kind === 'network' ||
      proxyRes.kind === 'parse' ||
      (proxyRes.kind === 'http' &&
        proxyRes.status !== undefined &&
        TRANSIENT_HTTP_STATUS.has(proxyRes.status)))

  if (shouldRetryProxy) {
    await sleep(RETRY_DELAY_MS)
    proxyRes = await fetchJsonOnce<T>(proxyUrl, body, false, PROXY_TIMEOUT_MS)
    if (proxyRes.ok) return proxyRes.data
  }

  if (!preferDirect && fallbackDirect && directUrl && shouldRetryProxy) {
    const directRes = await fetchJsonOnce<T>(directUrl, body, true, DIRECT_TIMEOUT_MS)
    if (directRes.ok) return directRes.data
  }

  throw formatFailure(proxyRes)
}

function unwrap<T>(resp: ApiResp<T>): T {
  if (resp.code !== 1) throw new Error(resp.msg || '操作失败，请稍后重试')
  return resp.data
}

export const api = {
  shopInfo: (shopToken: string = SITE.shopToken) =>
    post<ShopInfo>('/Shop/info', { token: shopToken }, { preferDirect: true, retryable: true }).then(unwrap),

  categoryList: (shopToken: string = SITE.shopToken) =>
    post<Category[]>(
      '/Shop/categoryList',
      {
        token: shopToken,
        goods_type: 'card',
      },
      { preferDirect: true, retryable: true }
    ).then(unwrap),

  goodsList: (categoryId: number, page = 1, shopToken: string = SITE.shopToken) =>
    post<{ list: Goods[]; total?: number }>(
      '/Shop/goodsList',
      {
        token: shopToken,
        keywords: '',
        category_id: categoryId,
        goods_type: 'card',
        current: page,
        pageSize: 50,
      },
      { preferDirect: true, retryable: true }
    ).then(unwrap),

  goodsInfo: (goodsKey: string) =>
    post<GoodsInfo>('/Shop/goodsInfo', { goods_key: goodsKey }, { preferDirect: true, retryable: true }).then(unwrap),

  userChannels: (shopUserToken: string) =>
    post<Channel[]>(
      '/Shop/getUserChannel',
      { token: shopUserToken },
      { preferDirect: true, retryable: true }
    ).then(unwrap),

  goodsPrice: (p: { goods_key: string; quantity: number; coupon_code: string; channel_id: number }) =>
    post<PriceInfo>('/Shop/getGoodsPrice', p, { preferDirect: true, retryable: true }).then(unwrap),

  /** 下单：成功返回 { total_amount, trade_no, payurl } */
  payOrder: (p: {
    goods_key: string
    quantity: number
    coupon_code: string
    channel_id: number
    contact: string
  }) =>
    post<PayOrderResult>('/Pay/order', { ...p, extend: {} }, { preferDirect: true, retryable: false }).then((r) => {
      if (r.code === 0) throw new Error(r.msg || '下单失败')
      return r.data
    }),

  /** 轮询支付状态：code===1 表示已支付 */
  payQuery: (tradeNo: string) =>
    post<unknown>('/Pay/query', { trade_no: tradeNo }, { preferDirect: true, retryable: true }),

  captchaStart: () =>
    post<CaptchaStart>('/Common/captchaStart', {}, { preferDirect: false, retryable: true })
      .then(unwrap)
      .then((cap) => ({ ...cap, img_url: proxify(cap.img_url), check_url: proxify(cap.check_url) })),

  /** 校验图形验证码，签名算法与官方前端一致 */
  captchaCheck: (cap: CaptchaStart, code: string) => {
    const sign = md5(md5(code + cap.ip) + 'JING')
    return post<{ ticket: string }>(cap.check_url, { code, sign }, { preferDirect: false, retryable: false }).then(
      unwrap
    )
  },

  orderList: (keywords: string, ticket: string, page = 1) =>
    post<{ list: OrderItem[]; total?: number }>(
      '/Order/list',
      {
        keywords,
        ticket,
        current: page,
        pageSize: 20,
      },
      { preferDirect: false, retryable: true }
    ).then(unwrap),

  orderInfo: (tradeNo: string, queryPassword?: string) =>
    post<Record<string, unknown>>(
      '/Order/info',
      {
        trade_no: tradeNo,
        query_password: queryPassword,
        dump: 1,
      },
      { preferDirect: false, retryable: true, fallbackDirect: true }
    ).then(unwrap),
}

// ---------- 工具函数 ----------

export function goodsImage(g: Goods): string | undefined {
  if (Array.isArray(g.images) && g.images.length > 0) return g.images[0]
  if (typeof g.images === 'string' && g.images) return g.images
  return g.cover || g.image || undefined
}

export function goodsPrice(g: Goods): string {
  const p = g.price ?? g.market_price
  if (p === undefined || p === null || p === '') return '—'
  const n = Number(p)
  return Number.isFinite(n) ? n.toFixed(2).replace(/\.00$/, '') : String(p)
}

export function goodsStock(g: Goods): number | undefined {
  const s = g.stock ?? g.inventory ?? g.extend?.stock_count
  return typeof s === 'number' ? s : undefined
}

/** 库存展示：与官方店铺一致，充足时显示"库存充足" */
export function goodsStockText(g: Goods): { text: string; available: boolean } {
  const s = goodsStock(g)
  if (s === undefined) return { text: '', available: true }
  if (s <= 0) return { text: '缺货', available: false }
  if (s >= 10) return { text: '库存充足', available: true }
  return { text: `仅剩 ${s} 件`, available: true }
}

export function channelName(c: Channel): string {
  return c.show_name || c.name || c.pay_name || c.channel_name || c.title || `支付渠道 ${c.id}`
}

export function channelIcon(c: Channel): string | undefined {
  return c.paytype?.icon || c.icon
}

/** 从订单详情中提取卡密列表：官方路径为 data.response.cards（字符串数组），其余候选键做防御式兜底 */
export function extractCards(data: Record<string, unknown>): string[] {
  // 官方卡网订单详情：卡密在 response.cards，导出链接在 response.export_cards_url
  const resp = data.response as Record<string, unknown> | undefined
  if (resp && Array.isArray(resp.cards)) {
    const out = resp.cards
      .map((c) => (typeof c === 'string' ? c.trim() : ''))
      .filter((c) => c.length > 0)
    if (out.length > 0) return out
  }
  const CANDIDATE_KEYS = ['cards', 'card', 'carmi', 'carmis', 'kami', 'card_list', 'secrets', 'card_info', 'order_cards']
  const out: string[] = []
  const pushVal = (v: unknown) => {
    if (typeof v === 'string' && v.trim()) out.push(v.trim())
    else if (v && typeof v === 'object') {
      const o = v as Record<string, unknown>
      for (const k of ['card', 'carmi', 'secret', 'code', 'password', 'content', 'card_no']) {
        if (typeof o[k] === 'string' && (o[k] as string).trim()) {
          out.push((o[k] as string).trim())
          return
        }
      }
    }
  }
  for (const key of CANDIDATE_KEYS) {
    const v = data[key]
    if (Array.isArray(v)) v.forEach(pushVal)
    else if (v) pushVal(v)
    if (out.length > 0) return out
  }
  // 兜底：扫描一层嵌套
  for (const v of Object.values(data)) {
    if (Array.isArray(v) && v.length > 0 && v.every((x) => typeof x === 'object' || typeof x === 'string')) {
      const before = out.length
      v.forEach(pushVal)
      if (out.length > before) return out
    }
  }
  return out
}

export function orderStatusBadge(status?: number): { text: string; variant: 'default' | 'secondary' | 'destructive' | 'outline' } {
  switch (status) {
    case 1:
      return { text: '已完成', variant: 'default' }
    case 0:
      return { text: '待支付', variant: 'secondary' }
    case 2:
      return { text: '已取消', variant: 'outline' }
    default:
      return { text: status === undefined ? '未知' : `状态 ${status}`, variant: 'outline' }
  }
}

export function formatTime(t?: number | string): string {
  if (!t) return ''
  const n = Number(t)
  const d = Number.isFinite(n) && n > 1e9 ? new Date(n * 1000) : new Date(String(t))
  if (Number.isNaN(d.getTime())) return String(t)
  return d.toLocaleString('zh-CN', { hour12: false })
}

// ---------- 联系方式格式（对应官方 contact_format） ----------

export interface ContactMeta {
  label: string
  placeholder: string
  validate: (v: string) => string | null
}

export function contactMeta(contactFormat: unknown): ContactMeta {
  let t = ''
  if (typeof contactFormat === 'string') t = contactFormat
  else if (contactFormat && typeof contactFormat === 'object') {
    const o = contactFormat as Record<string, unknown>
    t = String(o.type ?? o.format ?? o.field ?? '')
  }
  t = t.toLowerCase()

  if (t.includes('email') || t.includes('mail')) {
    return {
      label: '邮箱',
      placeholder: '请输入邮箱（用于接收/查询卡密）',
      validate: (v) => (/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(v) ? null : '请输入正确的邮箱地址'),
    }
  }
  if (t.includes('mobile') || t.includes('phone')) {
    return {
      label: '手机号',
      placeholder: '请输入手机号（用于查询订单）',
      validate: (v) => (/^1[3-9]\d{9}$/.test(v) ? null : '请输入正确的手机号'),
    }
  }
  if (t.includes('qq')) {
    return {
      label: 'QQ 号',
      placeholder: '请输入 QQ 号（用于查询订单）',
      validate: (v) => (/^[1-9]\d{4,10}$/.test(v) ? null : '请输入正确的 QQ 号'),
    }
  }
  return {
    label: '联系方式',
    placeholder: '请输入邮箱 / QQ 等（用于查询订单与接收卡密）',
    validate: (v) => (v.trim().length >= 5 ? null : '请输入有效的联系方式（至少 5 个字符）'),
  }
}
