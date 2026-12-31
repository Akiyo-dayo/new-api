// 卡网店铺配置 —— 优先从后台 TopUpLink 动态解析店铺 token，未配置时回退此处默认值
export const SITE = {
  // 卡网 API 同源代理前缀（/fk-api/* → https://catfk.com/shopApi/*）
  // 开发环境由 rsbuild dev proxy 转发；生产环境由 Caddy 反代（见部署说明）。
  // 验证码图片与订单列表依赖 PHP 会话 Cookie，必须走同源代理才能正常显示。
  apiBase: '/fk-api',
  // 卡网 API 直连地址（平台已开放动态 CORS，无状态接口优先浏览器直连以避开单源 IP 高防限流，失败自动回退代理）
  directApiBase: 'https://catfk.com/shopApi',
  // 默认店铺 token（店铺链接 https://catfk.com/shop/<token>），仅当后台 TopUpLink 未配 catfk 店铺链接时兜底
  shopToken: 'akiyo',
  // 品牌信息（与 new-api 中转站保持一致）
  brandName: '星炬学院',
  // 额度单位名称（new-api 后台可自定义，此处为「学分」）
  quotaUnit: '学分',
  // 中转站地址
  consoleUrl: 'https://newapi.akiyo.fun/',
} as const

/** 从后台配置的 TopUpLink（如 https://catfk.com/shop/akiyo）中动态提取店铺 token */
export function resolveShopToken(topupLink?: string | null): string {
  const raw = topupLink?.trim()
  if (raw) {
    try {
      const url = new URL(raw)
      if (/(^|\.)catfk\.com$/i.test(url.hostname)) {
        const m = url.pathname.match(/^\/shop\/([^/?#]+)/i)
        if (m?.[1]) {
          const decoded = decodeURIComponent(m[1]).trim()
          if (decoded) return decoded
        }
      }
    } catch {
      const m = raw.match(/catfk\.com\/shop\/([^/?#]+)/i)
      if (m?.[1]) {
        const decoded = decodeURIComponent(m[1]).trim()
        if (decoded) return decoded
      }
    }
  }
  return SITE.shopToken
}
