<template>
  <div class="mb-page">
    <!-- ====== 页头 ====== -->
    <div class="mb-head">
      <div>
        <h1>市场 BOLL 全景</h1>
        <p>以横截面聚合观察全 A 股布林带位置与带宽的趋势变化</p>
      </div>
      <div class="mb-head-tags">
        <span class="mb-tag">实时计算</span>
        <span class="mb-tag mb-tag-info">前复权 · {{ bollLabel }}</span>
      </div>
    </div>

    <!-- ====== 筛选栏 ====== -->
    <div class="mb-card mb-filter">
      <div class="mb-filter-row">
        <div class="mb-field">
          <label>起始日期</label>
          <input v-model="startDate" type="date" @input="onDateChange" @change="onDateChange" />
        </div>
        <div class="mb-field">
          <label>结束日期</label>
          <input v-model="endDate" type="date" @input="onDateChange" @change="onDateChange" />
        </div>
        <div class="mb-field">
          <label>股票池</label>
          <select v-model="poolPreset">
            <option value="all">全部 A 股（不含 ST）</option>
            <option value="main">沪深主板</option>
            <option value="chinext">创业板</option>
            <option value="star">科创板</option>
            <option value="bse">北交所</option>
            <option value="custom">自定义代码列表</option>
          </select>
        </div>
        <div class="mb-field mb-field-grow">
          <label>自定义代码</label>
          <input v-model="customCodes" type="text" placeholder="如 600519,000001"
                 :disabled="poolPreset !== 'custom'" />
        </div>
        <button class="mb-btn" :disabled="loading" @click="load">
          {{ loading ? '计算中…' : '查询' }}
        </button>
      </div>
      <div class="mb-quick-row">
        <span class="mb-quick-label">快捷区间</span>
        <button v-for="r in quickRanges" :key="r.days" type="button" class="mb-quick"
                :class="{ active: activeQuick === r.days }" @click="applyQuick(r.days)">
          {{ r.label }}
        </button>
        <label class="mb-st-toggle">
          <input v-model="includeST" type="checkbox" /> 包含 ST
        </label>
        <span v-if="result" class="mb-pool-hint">股票池 {{ result.pool_count }} 家 · 共 {{ result.items.length }} 个交易日</span>
      </div>
    </div>

    <div v-if="errMsg" class="mb-error">{{ errMsg }}</div>

    <!-- ====== KPI ====== -->
    <div class="mb-kpis">
      <div v-for="k in kpis" :key="k.label" class="mb-kpi">
        <div class="mb-kpi-label">{{ k.label }}</div>
        <div class="mb-kpi-value">{{ k.value }}</div>
        <div class="mb-kpi-delta" :style="{ color: k.up ? '#A32D2D' : '#3B6D11' }">{{ k.delta }}</div>
      </div>
    </div>

    <!-- ====== 主图：%B 六档占比堆叠 ====== -->
    <div class="mb-card">
      <div class="mb-card-head">
        <div class="mb-card-head-left">
          <span class="mb-card-title">%B 位置分布 · 全市场占比堆叠</span>
          <ChartConceptTip v-bind="helpMain" />
        </div>
        <span class="mb-card-hint">悬停查看某日，联动下方分布</span>
      </div>
      <div class="mb-legend">
        <span v-for="s in legendShades" :key="s.name" class="mb-legend-item">
          <i :style="{ background: s.color }"></i>{{ s.name }}
        </span>
      </div>
      <div class="mb-chart-wrap">
        <div ref="mainChartEl" class="mb-chart-main"></div>
        <div v-if="chartPlaceholder" class="mb-chart-empty">{{ chartPlaceholder }}</div>
      </div>
    </div>

    <!-- ====== 副图：BBW 分位带 + 中证全指 ====== -->
    <div class="mb-card">
      <div class="mb-card-head">
        <div class="mb-card-head-left">
          <span class="mb-card-title">布林带宽 BBW 分位带 · 叠加中证全指</span>
          <ChartConceptTip v-bind="helpBand" />
        </div>
      </div>
      <div class="mb-legend">
        <span class="mb-legend-item"><i style="background:#E6F1FB"></i>P10–P90</span>
        <span class="mb-legend-item"><i style="background:#85B7EB"></i>P25–P75</span>
        <span class="mb-legend-item"><i class="mb-legend-line" style="background:#185FA5"></i>BBW 中位数</span>
        <span class="mb-legend-item"><i class="mb-legend-line mb-legend-dash"></i>中证全指（右轴）</span>
      </div>
      <div class="mb-chart-wrap">
        <div ref="bandChartEl" class="mb-chart-band"></div>
        <div v-if="chartPlaceholder" class="mb-chart-empty">{{ chartPlaceholder }}</div>
      </div>
    </div>

    <!-- ====== 当日分布下钻 ====== -->
    <div class="mb-card">
      <div class="mb-card-head">
        <div class="mb-card-head-left">
          <span class="mb-card-title">{{ selectedPoint ? selectedPoint.date : '—' }} 当日 %B 分布</span>
          <ChartConceptTip v-bind="helpDrill" />
        </div>
        <span class="mb-card-hint">
          有效样本 {{ selectedPoint ? selectedPoint.sample_count : 0 }} / 全池 {{ result ? result.pool_count : 0 }} 家
        </span>
      </div>
      <div v-if="!selectedPoint" class="mb-empty">暂无数据，请点击「查询」</div>
      <div v-else class="mb-bars">
        <div v-for="row in drillRows" :key="row.name" class="mb-bar-row">
          <span class="mb-bar-name">{{ row.name }}</span>
          <div class="mb-bar-track">
            <div class="mb-bar-fill" :style="{ width: row.width + '%', background: row.color }"></div>
          </div>
          <span class="mb-bar-value">{{ row.ratio.toFixed(1) }}% · {{ row.count }} 家</span>
        </div>
      </div>

      <!-- 破轨深度阶梯：主图保持 6 档，强度分布在这里展开 -->
      <div v-if="depthRows.length" class="mb-depth">
        <div class="mb-depth-title">
          破轨深度 · 超轨幅度（上侧 %B−1 / 下侧 −%B，仅统计非挤压样本）
          <ChartConceptTip v-bind="helpDepth" />
        </div>
        <div v-for="row in depthRows" :key="row.label" class="mb-depth-row">
          <span class="mb-depth-label">{{ row.label }}</span>
          <div class="mb-depth-track">
            <div v-for="s in row.segments" :key="s.name" class="mb-depth-seg"
                 :style="{ width: s.width + '%', background: s.color }"
                 :title="s.name + '：' + s.count + ' 家（' + s.ratio.toFixed(1) + '%）'"></div>
            <span v-if="row.total === 0" class="mb-depth-empty">无破轨样本</span>
          </div>
          <span class="mb-depth-total">{{ row.total }} 家 · 重度以上 {{ row.heavy }}</span>
        </div>
        <div class="mb-depth-legend">
          <span v-for="(n, i) in depthNames" :key="n" class="mb-depth-legend-item">
            <i :style="{ background: DEPTH_COLORS_UP[i] }"></i>
            <i :style="{ background: DEPTH_COLORS_DOWN[i] }"></i>{{ n }}
          </span>
          <span class="mb-depth-legend-note">上侧红 / 下侧绿，颜色越深超轨越远；悬停分段看家数</span>
        </div>
      </div>

      <div v-if="breakSummary.length" class="mb-break-summary">
        <div v-for="s in breakSummary" :key="s">{{ s }}</div>
      </div>
    </div>

    <div class="mb-foot">
      口径：%B =（收盘价 − 下轨）/（上轨 − 下轨）= 0.5 + z/4（z 为偏离中轨的标准差倍数），0.5 即中轨；BBW =（上轨 − 下轨）/ 中轨。
      六档切点 {{ bucketEdges[0] }} / {{ bucketEdges[1] }}（−1σ）/ {{ bucketEdges[2] }} / {{ bucketEdges[3] }}（+1σ）/ {{ bucketEdges[4] }}，
      其中 0 / 1 为上下轨（±2σ）；固定 {{ bollLabel }}、前复权；K线不足 33 根、当日无数据、已退市均不纳入，占比分母为当日有效样本数。
      破轨 KPI 与「非挤压」计数剔除 Squeeze（BBW &lt; {{ squeezeThreshold }}）样本，避免带宽极窄时 %B 分母塌缩造成的假破轨；堆叠图档位仍为全样本。
      破轨深度按超轨幅度分 4 档（切点 {{ depthEdges[1] }} / {{ depthEdges[2] }} / {{ depthEdges[3] }}），仅统计非挤压样本，Σ = 非挤压破轨数，末档即强破轨（%B &gt; {{ strongUpper }} / &lt; {{ strongLower }}，|z|&gt;4σ）；主图仍保持 6 档，深度只在当日下钻展开。
      对照曲线为中证全指（000985，覆盖沪深全市场）；BBW 分位带是当日横截面分位，非历史分位。
      快捷区间按交易日估算为自然日，查询后日期框回显实际交易日首尾；环比按数值增减着色（增加红、减少绿）。
      ST 依据当前股票简称判断，历史戴帽/摘帽存在近似。
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount, nextTick } from 'vue'
import * as echarts from 'echarts'
import {
  fetchMarketBoll,
  type MarketBollQuery,
  type MarketBollResult,
  type MarketBollPoint,
} from '../api/market-boll'
import { fetchIndexDaily } from '../api/kline'
import ChartConceptTip, { type ChartConcept } from './ChartConceptTip.vue'

// ========== 六档配色与图例（自下而上，A 股红涨绿跌） ==========
// 档位名称由后端 params.bucket_edges 生成：以后调整边界只改后端一处，图例自动跟随。
const SHADES_COLORS = ['#3B6D11', '#97C459', '#E6F1FB', '#85B7EB', '#F09595', '#A32D2D']
const DEFAULT_EDGES = [0, 0.25, 0.5, 0.75, 1] // 未查询时的默认口径（±1σ）

// 破轨深度四档：按超轨幅度由浅到深，上侧红 / 下侧绿（A 股红涨绿跌）
const DEFAULT_DEPTH_EDGES = [0, 0.1, 0.25, 0.5]
const DEPTH_COLORS_UP = ['#F5C2C2', '#E88A8A', '#D05858', '#A32D2D']
const DEPTH_COLORS_DOWN = ['#B7D98C', '#8FC45B', '#639B30', '#3B6D11']

// ========== 筛选条件 ==========
// 时间条件只有「起止日期」一个来源：快捷按钮仅是填值助手，查询始终以日期框为准，
// 不再有隐藏的「当前模式」，避免改了日期却不生效。
const quickRanges = [
  { days: 30, label: '近 30 天' },
  { days: 60, label: '近 60 天' },
  { days: 120, label: '近 120 天' },
]
const TRADING_TO_CALENDAR = 1.5 // A 股约 243 交易日 / 365 自然日，用于把交易日窗口估算成自然日区间
const activeQuick = ref<number | null>(60) // 仅用于按钮高亮，不影响查询参数
const startDate = ref('')
const endDate = ref('')
const poolPreset = ref('all')
const customCodes = ref('')
const includeST = ref(false)

// ========== 数据与状态 ==========
const loading = ref(false)
const errMsg = ref('')
const result = ref<MarketBollResult | null>(null)
/** 全景页对照基准：中证全指 000985（覆盖沪深全市场，比上证更贴近等权宽度口径） */
const BENCHMARK_INDEX_CODE = '000985'
const indexCloses = ref<Record<string, number>>({})
const selectedIndex = ref(0)

// 口径全部由后端 params 回显驱动，未查询时用默认常量兜底
const bucketEdges = computed<number[]>(() => {
  const e = result.value?.params.bucket_edges
  return e && e.length === 5 ? e : DEFAULT_EDGES
})
const squeezeThreshold = computed(() => result.value?.params.squeeze_threshold ?? 0.05)
const strongUpper = computed(() => result.value?.params.strong_break_upper ?? 1.5)
const strongLower = computed(() => result.value?.params.strong_break_lower ?? -0.5)
const bollLabel = computed(() => {
  const p = result.value?.params
  return `BOLL(${p?.boll_n ?? 20}, ${p?.boll_k ?? 2})`
})
const depthEdges = computed<number[]>(() => {
  const e = result.value?.params.break_depth_edges
  return e && e.length === 4 ? e : DEFAULT_DEPTH_EDGES
})
/** 破轨深度档名由后端切点生成（超轨幅度：上侧 %B−1 / 下侧 −%B） */
const depthNames = computed(() => {
  const e = depthEdges.value
  return [
    `轻度 ${e[0]}~${e[1]}`,
    `中度 ${e[1]}~${e[2]}`,
    `重度 ${e[2]}~${e[3]}`,
    `极端 >${e[3]}`,
  ]
})

/** 六档名称按后端切点动态生成，避免前后端各写一份边界 */
const shades = computed(() => {
  const e = bucketEdges.value
  const names = [
    `破下轨 %B<${e[0]}`,
    `下轨区 ${e[0]}~${e[1]}`,
    `中下 ${e[1]}~${e[2]}`,
    `中上 ${e[2]}~${e[3]}`,
    `上轨区 ${e[3]}~${e[4]}`,
    `破上轨 %B>${e[4]}`,
  ]
  return names.map((name, i) => ({ name, color: SHADES_COLORS[i] }))
})
const legendShades = computed(() => [...shades.value].reverse())

// ========== 图表概念说明（标题旁 icon 的 hover 浮层） ==========
// 口径随后端 params 回显动态生成，避免把切点/阈值写死成第二份说明。
interface ChartHelp { title: string; concepts: ChartConcept[]; note?: string }

const helpMain = computed<ChartHelp>(() => {
  const e = bucketEdges.value
  return {
    title: '这张图在说什么',
    concepts: [
      { term: '%B 是什么', desc: '（收盘价 − 下轨）/（上轨 − 下轨）= 0.5 + z/4。0 是下轨、0.5 是中轨、1 是上轨；>1 破上轨、<0 破下轨。' },
      { term: '六档与堆叠', desc: `切点 ${e.join(' / ')}（${e[1]} / ${e[3]} 对应 ±1σ），由后端 params 下发。每个交易日把个股按 %B 归入六档，占比堆叠到 100%。` },
      { term: '分母', desc: '当日有效样本数：排除 K线不足 33 根、当日无数据、已退市，默认不含 ST。每天样本数会变。' },
      { term: '颜色', desc: 'A 股惯例：红色偏上轨（强势）、绿色偏下轨（弱势）、中间浅色代表贴近中轨。' },
    ],
    note: '看的是全市场个股的价格位置分布，不是指数涨跌；悬停某日可联动下方下钻。',
  }
})

const helpBand = computed<ChartHelp>(() => ({
  title: '这张图在说什么',
  concepts: [
    { term: 'BBW 是什么', desc: '（上轨 − 下轨）/ 中轨 = 4σ/MB，无量纲，衡量波动率「尺度」；与 %B 衡量价格「位置」互补。' },
    { term: 'P10 / P25 / P50 / P75 / P90', desc: '当日横截面分位：把当天全市场个股的 BBW 从小到大排序后取值，不是历史分位。P50 就是图例里的「BBW 中位数」。' },
    { term: '两条面积带', desc: '浅蓝 P10–P90 覆盖 80% 个股，深蓝 P25–P75 是中间 50%。带整体上下平移＝系统性波动升降；带变宽＝个股分化加大。' },
    { term: '右轴虚线', desc: '中证全指（000985）收盘，仅作方向对照。它市值加权，而宽度指标是等权口径，两者不必同步。' },
  ],
  note: `BBW 是 20 日滚动标准差，天然滞后；Squeeze（BBW < ${squeezeThreshold.value}）时 %B 分母塌缩会失真，此时破轨读数要配合「非挤压」口径看。`,
}))

const helpDrill = computed<ChartHelp>(() => ({
  title: '这张图在说什么',
  concepts: [
    { term: '当日下钻', desc: '悬停主图某一天后，把该日六档的家数与占比展开成横向条；分母仍是当日有效样本数。' },
    { term: '有效样本提示', desc: '右上角「有效样本 / 全池」显示有多少股票当天被纳入统计，缺口来自 K线不足、停牌、退市等。' },
    { term: '颜色', desc: '与主图六档一一对应，红色偏上轨、绿色偏下轨。' },
  ],
  note: '下方破轨深度是同一张下钻卡里的第二个视角，只统计非挤压样本。',
}))

const helpDepth = computed<ChartHelp>(() => {
  const e = depthEdges.value
  return {
    title: '这张图在说什么',
    concepts: [
      { term: '超轨幅度', desc: `上侧取 %B−1、下侧取 −%B，即超出轨道的距离（以带宽为单位）；按 ${e.join(' / ')} 切成 4 档。` },
      { term: '非挤压样本', desc: `剔除 BBW < ${squeezeThreshold.value} 的个股——带宽极窄时 %B 分母塌缩，一分钱波动也会显示成破轨。` },
      { term: '强破轨', desc: `%B > ${strongUpper.value} 或 < ${strongLower.value}（|z|>4σ），就是最深的第 4 档；四档之和 = 非挤压破轨数。` },
      { term: '颜色', desc: '上侧红 / 下侧绿，颜色越深超轨越远；悬停分段可看具体家数。' },
    ],
    note: '主图 6 档仍是全样本，深度分布只在这里展开，两者口径不同不要直接对账。',
  }
})

const mainChartEl = ref<HTMLDivElement | null>(null)
const bandChartEl = ref<HTMLDivElement | null>(null)
let mainChart: echarts.ECharts | null = null
let bandChart: echarts.ECharts | null = null
let resizeObserver: ResizeObserver | null = null
let zrBound = false

const pct = (v: number, n: number) => (n > 0 ? (v / n) * 100 : 0)
const fmtPct = (v: number) => v.toFixed(1) + '%'

/** 未查询 / 计算中 / 无数据时，图表区显示引导占位 */
const chartPlaceholder = computed(() => {
  if (loading.value) return '正在计算全市场 BOLL，请稍候…'
  if (!result.value) return '设置筛选条件后点击「查询」加载数据'
  if (!result.value.items.length) return '当前条件下没有可用数据'
  return ''
})

/** 按本地时区格式化为 YYYY-MM-DD，避免 toISOString 的 UTC 日期偏移 */
function formatLocalDate(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/**
 * 快捷按钮：把「近 N 个交易日」估算为自然日区间并填入日期框（不触发查询）。
 * 后端按交易日历裁剪实际输出，查询成功后日期框会回显真实的交易日首尾。
 */
function applyQuick(days: number) {
  const end = new Date()
  const start = new Date(end)
  start.setDate(start.getDate() - Math.ceil(days * TRADING_TO_CALENDAR))
  startDate.value = formatLocalDate(start)
  endDate.value = formatLocalDate(end)
  activeQuick.value = days
  errMsg.value = ''
}

/** 手动修改日期后取消快捷按钮高亮；查询回显是程序赋值，不触发 DOM 事件 */
function onDateChange() {
  activeQuick.value = null
}

// ========== KPI ==========
interface Kpi { label: string; value: string; delta: string; up: boolean }

const kpis = computed<Kpi[]>(() => {
  const items = result.value?.items ?? []
  const blank: Kpi[] = ['站上中轨占比', '破上轨(非挤压)', '破下轨(非挤压)', 'BBW 中位数'].map(label => ({
    label, value: '—', delta: '—', up: true,
  }))
  if (!items.length) return blank

  const last = items[items.length - 1]
  const prev = items.length > 1 ? items[items.length - 2] : null
  const build = (label: string, value: string, cur: number, pre: number | null, suffix: string, digits: number): Kpi => {
    if (pre === null) return { label, value, delta: '—', up: true }
    const d = cur - pre
    const up = d >= 0
    return {
      label,
      value,
      delta: `${up ? '+' : ''}${d.toFixed(digits)}${suffix} 较前日`,
      up,
    }
  }
  return [
    build('站上中轨占比', fmtPct(pct(last.above_mid_count, last.sample_count)),
      pct(last.above_mid_count, last.sample_count),
      prev ? pct(prev.above_mid_count, prev.sample_count) : null, ' pt', 1),
    // 破轨 KPI 用非挤压口径：Squeeze 下 %B 分母塌缩，全样本破轨家数含大量噪声
    build('破上轨(非挤压)', String(last.break_upper_nonsqueeze),
      last.break_upper_nonsqueeze, prev ? prev.break_upper_nonsqueeze : null, ' 家', 0),
    build('破下轨(非挤压)', String(last.break_lower_nonsqueeze),
      last.break_lower_nonsqueeze, prev ? prev.break_lower_nonsqueeze : null, ' 家', 0),
    build('BBW 中位数', last.bbw_p50.toFixed(3), last.bbw_p50, prev ? prev.bbw_p50 : null, '', 3),
  ]
})

// ========== 当日分布下钻 ==========
const selectedPoint = computed<MarketBollPoint | null>(() => result.value?.items[selectedIndex.value] ?? null)

const drillRows = computed(() => {
  const p = selectedPoint.value
  if (!p) return []
  const max = Math.max(...p.buckets, 1)
  return shades.value.map((s, k) => ({
    name: s.name,
    color: s.color,
    count: p.buckets[k],
    ratio: pct(p.buckets[k], p.sample_count),
    width: (p.buckets[k] / max) * 100,
  })).reverse()
})

// ========== 破轨深度阶梯（主图仍 6 档，深度只在下钻卡片展开） ==========
interface DepthSegment {
  name: string
  count: number
  ratio: number
  width: number
  color: string
}
interface DepthRow {
  label: string
  total: number
  heavy: number       // 重度 + 极端，衡量真正脱离轨道的家数
  segments: DepthSegment[]
}

const depthRows = computed<DepthRow[]>(() => {
  const p = selectedPoint.value
  if (!p) return []
  const build = (label: string, counts: number[], total: number, colors: string[]): DepthRow => ({
    label,
    total,
    heavy: (counts[2] ?? 0) + (counts[3] ?? 0),
    segments: depthNames.value.map((name, i) => {
      const count = counts[i] ?? 0
      const ratio = pct(count, total)
      return { name, count, ratio, width: ratio, color: colors[i] }
    }),
  })
  // 后端尚未重启时新字段可能缺失，兜底为空数组/0，避免整页渲染失败
  return [
    build('破上轨', p.break_depth_upper ?? [], p.break_upper_nonsqueeze ?? 0, DEPTH_COLORS_UP),
    build('破下轨', p.break_depth_lower ?? [], p.break_lower_nonsqueeze ?? 0, DEPTH_COLORS_DOWN),
  ]
})

/** 当日破轨的可信口径摘要：全样本 → 非挤压 → 强破轨，逐层收窄 */
const breakSummary = computed(() => {
  const p = selectedPoint.value
  if (!p) return []
  return [
    `破上轨：全样本 ${p.buckets[5]} 家 · 非挤压 ${p.break_upper_nonsqueeze} 家 · 强破轨 ${p.strong_break_upper} 家`,
    `破下轨：全样本 ${p.buckets[0]} 家 · 非挤压 ${p.break_lower_nonsqueeze} 家 · 强破轨 ${p.strong_break_lower} 家`,
    `Squeeze ${fmtPct(pct(p.squeeze_count, p.sample_count))} · 强破轨阈值 %B>${strongUpper.value} / %B<${strongLower.value}`,
  ]
})

// ========== 主图：%B 六档堆叠 ==========
function renderMainChart() {
  const items = result.value?.items ?? []
  if (!mainChart) return
  if (!items.length) { mainChart.clear(); return }

  const dates = items.map(i => i.date)
  const sh = shades.value
  const series: any[] = sh.map((s, k) => ({
    name: s.name,
    type: 'line',
    stack: 'pctB',
    data: items.map(i => +pct(i.buckets[k], i.sample_count).toFixed(2)),
    symbol: 'none',
    lineStyle: { width: 0, color: s.color },
    itemStyle: { color: s.color },
    areaStyle: { color: s.color },
    emphasis: { disabled: true },
  }))

  mainChart.setOption({
    animation: false,
    grid: { left: 52, right: 18, top: 14, bottom: 30 },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'line', lineStyle: { color: '#444441', width: 1 } },
      backgroundColor: 'rgba(255,255,255,.97)',
      borderColor: '#e5e5e5',
      textStyle: { color: '#333', fontSize: 12 },
      formatter: (params: any) => {
        const arr = Array.isArray(params) ? params : [params]
        const p = items[arr[0]?.dataIndex ?? 0]
        if (!p) return ''
        const rows = [5, 4, 3, 2, 1, 0].map(k =>
          `<div style="display:flex;gap:8px;align-items:center;line-height:1.7">
             <span style="width:8px;height:8px;border-radius:2px;background:${sh[k].color}"></span>
             <span style="flex:1">${sh[k].name}</span>
             <b>${fmtPct(pct(p.buckets[k], p.sample_count))}</b>
           </div>`).join('')
        return `<div style="margin-bottom:4px;color:#888">${p.date} · 有效样本 ${p.sample_count}</div>${rows}
          <div style="margin-top:5px;padding-top:5px;border-top:1px solid #eee;line-height:1.7">
            站上中轨 <b>${fmtPct(pct(p.above_mid_count, p.sample_count))}</b><br>
            破上轨 全样本 <b>${p.buckets[5]}</b> · 非挤压 <b>${p.break_upper_nonsqueeze}</b> · 强破轨 <b>${p.strong_break_upper}</b><br>
            破下轨 全样本 <b>${p.buckets[0]}</b> · 非挤压 <b>${p.break_lower_nonsqueeze}</b> · 强破轨 <b>${p.strong_break_lower}</b><br>
            新增破上/下轨 ${p.new_break_upper}/${p.new_break_lower} 家
            · 开口扩大 ${fmtPct(pct(p.expanding_count, p.sample_count))}
            · Squeeze ${fmtPct(pct(p.squeeze_count, p.sample_count))}
          </div>`
      },
    },
    xAxis: {
      type: 'category', data: dates, boundaryGap: false,
      axisLine: { lineStyle: { color: '#d9d9d9' } },
      axisTick: { show: false },
      axisLabel: { color: '#888', fontSize: 11, formatter: (v: string) => v.slice(5) },
    },
    yAxis: {
      type: 'value', min: 0, max: 100,
      axisLabel: { color: '#888', fontSize: 11, formatter: '{value}%' },
      splitLine: { lineStyle: { color: '#eee', type: 'dashed' } },
    },
    series,
  } as echarts.EChartsCoreOption, true)
  bindHover()
}

/** 悬停主图时联动下方「当日 %B 分布」 */
function bindHover() {
  if (!mainChart || zrBound) return
  zrBound = true
  mainChart.getZr().on('mousemove', (e: any) => {
    const items = result.value?.items ?? []
    if (!items.length || !mainChart) return
    const x = mainChart.convertFromPixel({ xAxisIndex: 0 }, e.offsetX) as number
    if (typeof x !== 'number' || !Number.isFinite(x)) return
    const idx = Math.max(0, Math.min(items.length - 1, Math.round(x)))
    if (idx !== selectedIndex.value) selectedIndex.value = idx
  })
}

// ========== 副图：BBW 分位带 + 中证全指 ==========
function renderBandChart() {
  const items = result.value?.items ?? []
  if (!bandChart) return
  if (!items.length) { bandChart.clear(); return }

  const dates = items.map(i => i.date)
  const p10 = items.map(i => i.bbw_p10)
  const p25 = items.map(i => i.bbw_p25)
  const p50 = items.map(i => i.bbw_p50)
  const outer = items.map(i => +(i.bbw_p90 - i.bbw_p10).toFixed(6))
  const inner = items.map(i => +(i.bbw_p75 - i.bbw_p25).toFixed(6))
  const idxData = items.map(i => indexCloses.value[i.date] ?? null)

  // 两条面积带用 stack 基线技巧绘制。tooltip.trigger='axis' 时 ECharts 会让系列进入
  // emphasis 并自动提亮 areaStyle，极浅的 #E6F1FB 会被提成近白色，看起来整条带消失。
  // 与主图六档一致禁用 emphasis，并显式锁定 areaStyle 的颜色与不透明度。
  const hiddenBase = (name: string, data: number[], stack: string) => ({
    name, type: 'line', stack, data, symbol: 'none', silent: true,
    lineStyle: { opacity: 0 }, areaStyle: { opacity: 0 }, itemStyle: { opacity: 0 },
    emphasis: { disabled: true },
  })
  const series: any[] = [
    hiddenBase('__p10', p10, 'outer'),
    {
      name: 'P10–P90', type: 'line', stack: 'outer', data: outer, symbol: 'none', silent: true,
      lineStyle: { opacity: 0 }, areaStyle: { color: '#E6F1FB', opacity: 1 }, itemStyle: { color: '#E6F1FB' },
      emphasis: { disabled: true, areaStyle: { color: '#E6F1FB', opacity: 1 } },
    },
    hiddenBase('__p25', p25, 'inner'),
    {
      name: 'P25–P75', type: 'line', stack: 'inner', data: inner, symbol: 'none', silent: true,
      lineStyle: { opacity: 0 }, areaStyle: { color: '#85B7EB', opacity: 1 }, itemStyle: { color: '#85B7EB' },
      emphasis: { disabled: true, areaStyle: { color: '#85B7EB', opacity: 1 } },
    },
    {
      name: 'BBW 中位数', type: 'line', data: p50, symbol: 'none', z: 5,
      lineStyle: { width: 2, color: '#185FA5' }, itemStyle: { color: '#185FA5' },
      emphasis: { disabled: true },
    },
    {
      name: '中证全指（右轴）', type: 'line', yAxisIndex: 1, data: idxData, symbol: 'none',
      connectNulls: true, z: 6,
      lineStyle: { width: 1.6, color: '#888780', type: 'dashed' }, itemStyle: { color: '#888780' },
      emphasis: { disabled: true },
    },
  ]

  bandChart.setOption({
    animation: false,
    grid: { left: 52, right: 56, top: 14, bottom: 30 },
    tooltip: {
      trigger: 'axis',
      axisPointer: { type: 'line', lineStyle: { color: '#444441', width: 1 } },
      backgroundColor: 'rgba(255,255,255,.97)',
      borderColor: '#e5e5e5',
      textStyle: { color: '#333', fontSize: 12 },
      formatter: (params: any) => {
        const arr = Array.isArray(params) ? params : [params]
        const p = items[arr[0]?.dataIndex ?? 0]
        if (!p) return ''
        const ix = indexCloses.value[p.date]
        return `<div style="margin-bottom:4px;color:#888">${p.date}</div>
          <div>BBW P10 <b>${p.bbw_p10.toFixed(4)}</b> · P25 <b>${p.bbw_p25.toFixed(4)}</b></div>
          <div>BBW 中位数 <b>${p.bbw_p50.toFixed(4)}</b> · P75 <b>${p.bbw_p75.toFixed(4)}</b> · P90 <b>${p.bbw_p90.toFixed(4)}</b></div>
          <div>中证全指 <b>${ix !== undefined ? ix.toFixed(2) : '—'}</b></div>`
      },
    },
    xAxis: {
      type: 'category', data: dates, boundaryGap: false,
      axisLine: { lineStyle: { color: '#d9d9d9' } },
      axisTick: { show: false },
      axisLabel: { color: '#888', fontSize: 11, formatter: (v: string) => v.slice(5) },
    },
    yAxis: [
      {
        type: 'value', min: 0,
        max: (v: any) => +(v.max * 1.08).toFixed(4),
        axisLabel: { color: '#888', fontSize: 11, formatter: (v: number) => v.toFixed(2) },
        splitLine: { lineStyle: { color: '#eee', type: 'dashed' } },
      },
      {
        type: 'value', position: 'right', scale: true,
        axisLabel: { color: '#999', fontSize: 11 },
        splitLine: { show: false },
      },
    ],
    series,
  } as echarts.EChartsCoreOption, true)
}

// ========== 大盘对照（沿用现有指数日线接口，失败不影响主流程） ==========
function normDate(s: string): string {
  const d = s.replace(/-/g, '')
  return d.length === 8 ? `${d.slice(0, 4)}-${d.slice(4, 6)}-${d.slice(6, 8)}` : s
}

async function loadIndex(start: string, end: string) {
  try {
    const r = await fetchIndexDaily(start, end, BENCHMARK_INDEX_CODE)
    const m: Record<string, number> = {}
    for (const it of r.items) m[normDate(it.date)] = it.close
    indexCloses.value = m
    renderBandChart()
  } catch {
    indexCloses.value = {}
  }
}

// ========== 查询 ==========
async function load() {
  if (loading.value) return
  loading.value = true
  errMsg.value = ''
  try {
    const q: MarketBollQuery = { includeST: includeST.value }
    if (!startDate.value || !endDate.value) throw new Error('请选择起始与结束日期')
    if (startDate.value > endDate.value) throw new Error('起始日期不能晚于结束日期')
    q.start = startDate.value
    q.end = endDate.value
    if (poolPreset.value === 'custom') {
      const codes = customCodes.value.split(/[,，\s]+/).map(s => s.trim()).filter(Boolean)
      if (!codes.length) throw new Error('请输入自定义股票代码，多个用逗号分隔')
      q.codes = codes
    } else if (poolPreset.value !== 'all') {
      q.boards = [poolPreset.value]
    }

    const data = await fetchMarketBoll(q)
    result.value = data
    indexCloses.value = {}
    // 回显后端按交易日历裁剪后的真实区间；无数据时不覆盖日期框
    if (data.start_date && data.end_date) {
      startDate.value = data.start_date
      endDate.value = data.end_date
    }
    selectedIndex.value = Math.max(0, data.items.length - 1)
    await nextTick()
    renderMainChart()
    renderBandChart()
    if (data.items.length) void loadIndex(data.start_date, data.end_date)
  } catch (e) {
    errMsg.value = (e as Error).message || '查询失败'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  if (mainChartEl.value) mainChart = echarts.init(mainChartEl.value)
  if (bandChartEl.value) bandChart = echarts.init(bandChartEl.value)
  resizeObserver = new ResizeObserver(() => {
    mainChart?.resize()
    bandChart?.resize()
  })
  if (mainChartEl.value) resizeObserver.observe(mainChartEl.value)
  if (bandChartEl.value) resizeObserver.observe(bandChartEl.value)
  // 默认填充近 60 天区间；不自动查询，等用户点击「查询」
  applyQuick(60)
})

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  mainChart?.dispose()
  bandChart?.dispose()
  mainChart = null
  bandChart = null
})
</script>

<style scoped>
.mb-page { max-width: 1440px; margin: 0 auto; padding-bottom: 24px; }

/* ===== 页头 ===== */
.mb-head {
  display: flex; align-items: baseline; justify-content: space-between;
  margin-bottom: 16px;
}
.mb-head h1 { font-size: 22px; font-weight: 700; color: #1a1a2e; margin-bottom: 4px; }
.mb-head p { font-size: 13px; color: #999; }
.mb-head-tags { display: flex; gap: 8px; align-items: center; }
.mb-tag {
  font-size: 12px; color: #888; border: 1px solid #e8e8e8;
  border-radius: 10px; padding: 2px 10px; background: #fff;
}
.mb-tag-info { background: #e6f4ff; color: #1677ff; border-color: #bae0ff; }

/* ===== 卡片 ===== */
.mb-card {
  background: #fff; border: 1px solid #e8e8e8; border-radius: 8px;
  padding: 14px 16px; margin-bottom: 14px;
}
.mb-card-head {
  display: flex; justify-content: space-between; align-items: baseline; margin-bottom: 10px;
}
.mb-card-head-left { display: flex; align-items: center; min-width: 0; }
.mb-card-title { font-size: 14px; font-weight: 600; color: #1a1a2e; }
.mb-card-hint { font-size: 12px; color: #999; }
.mb-error {
  background: #fff1f0; border: 1px solid #ffccc7; color: #cf1322;
  border-radius: 6px; padding: 10px 14px; font-size: 13px; margin-bottom: 14px;
}

/* ===== 筛选栏 ===== */
.mb-filter-row { display: flex; flex-wrap: wrap; gap: 12px; align-items: flex-end; }
.mb-field { display: flex; flex-direction: column; gap: 5px; }
.mb-field label { font-size: 12px; color: #888; }
.mb-field select, .mb-field input {
  height: 30px; min-width: 132px; padding: 0 8px; font-size: 13px;
  border: 1px solid #d9d9d9; border-radius: 5px; background: #fff; color: #333;
  outline: none;
}
.mb-field select:focus, .mb-field input:focus { border-color: #1677ff; }
.mb-field input:disabled { background: #fafafa; color: #aaa; }
.mb-field-grow { flex: 1; min-width: 160px; }
.mb-field-grow input { width: 100%; }
.mb-btn {
  height: 30px; padding: 0 20px; font-size: 13px; color: #fff;
  background: #1677ff; border: none; border-radius: 5px; cursor: pointer;
}
.mb-btn:hover:not(:disabled) { background: #4096ff; }
.mb-btn:disabled { background: #91caff; cursor: not-allowed; }

.mb-quick-row { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-top: 12px; }
.mb-quick-label { font-size: 12px; color: #888; margin-right: 2px; }
.mb-quick {
  height: 26px; padding: 0 12px; font-size: 12px; color: #555;
  background: #fff; border: 1px solid #d9d9d9; border-radius: 14px; cursor: pointer;
}
.mb-quick:hover { border-color: #1677ff; color: #1677ff; }
.mb-quick.active { background: #e6f4ff; border-color: #1677ff; color: #1677ff; }
.mb-st-toggle { font-size: 12px; color: #666; display: flex; align-items: center; gap: 4px; cursor: pointer; margin-left: 6px; }
.mb-pool-hint { font-size: 12px; color: #999; margin-left: auto; }

/* ===== KPI ===== */
.mb-kpis {
  display: grid; grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px; margin-bottom: 14px;
}
.mb-kpi { background: #fafafa; border-radius: 8px; padding: 12px 14px; }
.mb-kpi-label { font-size: 12px; color: #888; margin-bottom: 6px; }
.mb-kpi-value { font-size: 24px; font-weight: 500; color: #1a1a2e; line-height: 1.2; }
.mb-kpi-delta { font-size: 12px; margin-top: 4px; }

/* ===== 图例与图表 ===== */
.mb-legend { display: flex; flex-wrap: wrap; gap: 14px; margin-bottom: 8px; }
.mb-legend-item { display: flex; align-items: center; gap: 5px; font-size: 12px; color: #777; }
.mb-legend-item i {
  display: inline-block; width: 10px; height: 10px; border-radius: 2px;
}
.mb-legend-line { height: 2px !important; border-radius: 0 !important; }
.mb-legend-dash {
  background: repeating-linear-gradient(to right, #888780 0 4px, transparent 4px 7px) !important;
}
.mb-chart-main { width: 100%; height: 280px; }
.mb-chart-band { width: 100%; height: 230px; }
.mb-chart-wrap { position: relative; }
.mb-chart-empty {
  position: absolute; inset: 0; display: flex; align-items: center; justify-content: center;
  color: #aaa; font-size: 13px; background: rgba(255, 255, 255, .72);
}
.mb-empty { padding: 24px 0; text-align: center; color: #aaa; font-size: 13px; }

/* ===== 当日分布 ===== */
.mb-bars { display: flex; flex-direction: column; gap: 8px; }
.mb-bar-row { display: flex; align-items: center; gap: 10px; }
.mb-bar-name { width: 108px; flex-shrink: 0; font-size: 12px; color: #777; }
.mb-bar-track { flex: 1; height: 14px; background: #f5f5f5; border-radius: 4px; overflow: hidden; }
.mb-bar-fill { height: 100%; border-radius: 4px; }
.mb-bar-value { width: 100px; text-align: right; font-size: 12px; color: #555; }

/* ===== 破轨深度阶梯 ===== */
.mb-depth { margin-top: 14px; padding-top: 12px; border-top: 1px dashed #eee; }
.mb-depth-title {
  display: flex; align-items: center; font-size: 12px; color: #666; margin-bottom: 8px;
}
.mb-depth-row { display: flex; align-items: center; gap: 10px; margin-bottom: 6px; }
.mb-depth-label { width: 52px; flex-shrink: 0; font-size: 12px; color: #777; }
.mb-depth-track {
  position: relative; flex: 1; display: flex; height: 16px;
  background: #f5f5f5; border-radius: 4px; overflow: hidden;
}
.mb-depth-seg { height: 100%; }
.mb-depth-empty {
  position: absolute; inset: 0; display: flex; align-items: center;
  justify-content: center; font-size: 11px; color: #aaa;
}
.mb-depth-total { width: 158px; flex-shrink: 0; text-align: right; font-size: 12px; color: #555; }
.mb-depth-legend { display: flex; flex-wrap: wrap; gap: 12px; align-items: center; margin-top: 6px; }
.mb-depth-legend-item { display: flex; align-items: center; gap: 3px; font-size: 11px; color: #888; }
.mb-depth-legend-item i { display: inline-block; width: 9px; height: 9px; border-radius: 2px; }
.mb-depth-legend-note { font-size: 11px; color: #aaa; }

.mb-break-summary {
  display: flex; flex-wrap: wrap; gap: 6px 18px;
  margin-top: 12px; padding-top: 10px; border-top: 1px dashed #eee;
  font-size: 12px; color: #777; line-height: 1.7;
}

.mb-foot { font-size: 11px; color: #aaa; line-height: 1.8; margin-top: 4px; }

@media (max-width: 900px) {
  .mb-kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
</style>
