/**
 * 全市场 BOLL 宏观趋势 API
 * 对应后端: GET /api/v1/market-boll
 */

import { getToken } from '../utils/auth'

const BASE = '/api/v1/market-boll'

// ========== 类型定义 ==========

/** 口径回显 */
export interface MarketBollParams {
  boll_n: number
  boll_k: number
  min_klines: number
  adjust: string          // qfq = 前复权
  exclude_st: boolean
  boards: string[]
  codes: string[]
  /** 六档的 5 个切点 [0, -1σ, 0.5, +1σ, 1]，图例按此生成，避免前端再硬编码阈值 */
  bucket_edges: number[]
  squeeze_threshold: number   // BBW 低于此值视为波动率挤压
  strong_break_upper: number  // %B 高于此值算强破上轨
  strong_break_lower: number  // %B 低于此值算强破下轨
  /** 破轨深度 4 档的下界 [0, 0.1, 0.25, 0.5]，按超轨幅度分档 */
  break_depth_edges: number[]
}

/** 单个交易日的全市场横截面聚合结果 */
export interface MarketBollPoint {
  date: string            // YYYY-MM-DD
  trade_date: number      // YYYYMMDD
  sample_count: number    // 当日有效样本数（所有占比的分母）
  /** 六档家数：[破下轨, 下轨区, 中下, 中上, 上轨区, 破上轨]，切点见 params.bucket_edges */
  buckets: number[]
  above_mid_count: number // 站上中轨家数
  new_break_upper: number // 当日新增破上轨家数
  new_break_lower: number // 当日新增破下轨家数
  expanding_count: number // BBW 较前日扩大家数
  squeeze_count: number   // BBW < squeeze_threshold 挤压家数

  /** 非挤压破轨：剔除 Squeeze 样本后的破轨存量，是 buckets[5]/buckets[0] 的子集 */
  break_upper_nonsqueeze: number
  break_lower_nonsqueeze: number
  /** 破轨深度阶梯：按超轨幅度分 4 档，仅统计非挤压样本；Σ = break_*_nonsqueeze，末档 = strong_break_* */
  break_depth_upper: number[]
  break_depth_lower: number[]
  /** 强破轨：非挤压破轨中 %B > strong_break_upper / < strong_break_lower 的家数 */
  strong_break_upper: number
  strong_break_lower: number
  bbw_p10: number
  bbw_p25: number
  bbw_p50: number
  bbw_p75: number
  bbw_p90: number
}

export interface MarketBollResult {
  start_date: string
  end_date: string
  pool_count: number
  params: MarketBollParams
  items: MarketBollPoint[]
}

export interface MarketBollQuery {
  days?: number           // 近 N 个交易日，默认 60
  start?: string          // YYYY-MM-DD，与 end 同时传入时优先自定义区间
  end?: string
  boards?: string[]
  codes?: string[]
  includeST?: boolean
}

// ========== 请求封装 ==========

async function request<T>(url: string): Promise<T> {
  const token = getToken()
  const res = await fetch(url, {
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
  })
  if (!res.ok) {
    const body = await res.json().catch(() => ({}))
    throw new Error(body.error || `HTTP ${res.status}`)
  }
  const json = await res.json()
  return json.data ?? json
}

/** 查询全市场 BOLL 宽度时序（实时计算，不落表） */
export async function fetchMarketBoll(q: MarketBollQuery = {}): Promise<MarketBollResult> {
  const p = new URLSearchParams()
  if (q.start && q.end) {
    p.set('start', q.start)
    p.set('end', q.end)
  } else if (q.days) {
    p.set('days', String(q.days))
  }
  if (q.boards?.length) p.set('boards', q.boards.join(','))
  if (q.codes?.length) p.set('codes', q.codes.join(','))
  if (q.includeST) p.set('include_st', 'true')
  return request<MarketBollResult>(`${BASE}?${p.toString()}`)
}
