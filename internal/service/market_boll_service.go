package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"stock-ai/internal/backtest/indicator/technical"
	"stock-ai/internal/db"
	"stock-ai/internal/model"
)

// ========== 全市场 BOLL 宏观趋势（实时计算版） ==========
//
// 核心口径：不对不同价格的股票直接平均 MB/UP/DN，而是聚合两个无量纲派生量：
//   %B  = (Close − DN) / (UP − DN)   价格在带内的相对位置，0.5 = 中轨
//   BBW = (UP − DN) / MB            带宽（波动率）
// 二者由 technical.BuildBOLLSeries 计算，与选股 BOLL 信号共用同一实现，避免口径漂移。
//
// 数据链路（一次取数、单遍计算）：
//   交易日历 → 输出轴 + 预热起点 → 区间批量收盘价 → 按代码分组算全序列 BOLL → 按交易日汇入聚合桶
// 计算量与「观察天数」解耦：每只股票只算一次 BOLL，而不是每天重算 250 根K线。

const (
	// MarketBollDefaultDays 默认观察窗口（交易日）
	MarketBollDefaultDays = 60
	// MarketBollMaxDays 单次查询最大观察窗口，防止大区间拖垮 DB
	MarketBollMaxDays = 250
	// MarketBollWarmupDays 预热交易日数：保证输出首日就有 ≥ BollMinKlines 根K线
	MarketBollWarmupDays = technical.BollMinKlines + 5
	// MarketBollSqueezeThreshold BBW 低于该值视为波动率挤压（Squeeze）。
	// 此时 4σ 分母极小，%B 会被微小价格波动放大，破轨读数需另给非挤压口径。
	MarketBollSqueezeThreshold = 0.05

	// 六档内边界：%B = 0.5 + z/4（z 为偏离中轨的标准差倍数）。
	// 0 / 1 是布林带上下轨（±2σ，硬锚点），0.5 是中轨（z=0），
	// 0.25 / 0.75 对应 ±1σ，替换了原先无依据的 0.2 / 0.8（±1.2σ）。
	MarketBollEdgeLower = 0.25
	MarketBollEdgeMid   = 0.50
	MarketBollEdgeUpper = 0.75

	// 破轨深度切点：超轨幅度 excess = %B − 1（上侧）/ −%B（下侧），
	// 把破轨样本分成 轻度(0~0.1] / 中度(0.1~0.25] / 重度(0.25~0.5] / 极端(>0.5) 四档。
	// 0.1 / 0.25 / 0.5 个带宽分别对应 z≈2.4σ / 3σ / 4σ，用于还原被六档压平的破轨强度。
	MarketBollBreakDepthEdge1 = 0.10
	MarketBollBreakDepthEdge2 = 0.25
	MarketBollBreakDepthEdge3 = 0.50

	// 强破轨 = 破轨深度阶梯的「极端」档（excess > 0.5，即 |z|>4σ）。
	// 由切点推导，避免两处独立硬编码。
	MarketBollStrongBreakUpper = 1 + MarketBollBreakDepthEdge3
	MarketBollStrongBreakLower = -MarketBollBreakDepthEdge3

	marketBollDepthEpsilon = 1e-9 // 吸收 b−1 的浮点误差，保证恰好落在切点上时归左档
	marketBollMaxCodes     = 1000 // 自定义股票池代码数上限
)

// MarketBollQuery 查询参数（由 Handler 解析后传入）
type MarketBollQuery struct {
	Start     string   // YYYY-MM-DD，空 = 按 Days 取最近 N 个交易日
	End       string   // YYYY-MM-DD，空 = 最新交易日
	Days      int      // 观察交易日数，默认 MarketBollDefaultDays
	Boards    []string // 板块白名单 main/chinext/star/bse，空 = 全部
	Codes     []string // 自定义代码列表（6 位纯数字），空 = 全部
	IncludeST bool     // true = 包含 ST（默认排除）
}

// MarketBollParams 口径回显，供前端标注与生成图例。
// 档位边界由后端统一回显，避免前端再硬编码一份阈值。
type MarketBollParams struct {
	BollN     int      `json:"boll_n"`
	BollK     int      `json:"boll_k"`
	MinKlines int      `json:"min_klines"`
	Adjust    string   `json:"adjust"` // qfq：daily_kline 同步时统一使用 adapter.AdjQFQ
	ExcludeST bool     `json:"exclude_st"`
	Boards    []string `json:"boards"`
	Codes     []string `json:"codes"`
	// BucketEdges 六档的 5 个切点：[0, ±1σ下界, 0.5, ±1σ上界, 1]，前端据此生成 6 档图例
	BucketEdges      []float64 `json:"bucket_edges"`
	SqueezeThreshold float64   `json:"squeeze_threshold"`
	StrongBreakUpper float64   `json:"strong_break_upper"`
	StrongBreakLower float64   `json:"strong_break_lower"`
	// BreakDepthEdges 破轨深度 4 档的下界 [0, 0.1, 0.25, 0.5]，前端据此生成阶梯图例
	BreakDepthEdges []float64 `json:"break_depth_edges"`
}

// MarketBollPoint 单个交易日的全市场横截面聚合结果。
// Buckets 固定 6 档，顺序（自下而上）与前端堆叠图一致：
//
//	[0] 破下轨 %B<0 / [1] 下轨区 0~0.25 / [2] 中下 0.25~0.5
//	[3] 中上 0.5~0.75 / [4] 上轨区 0.75~1 / [5] 破上轨 %B>1
//
// 破轨衍生口径的包含关系（均为 Buckets[5]/Buckets[0] 的子集，不影响 sample_count 分母）：
//
//	Buckets[5] ⊇ BreakUpperNonSqueeze = Σ BreakDepthUpper
//	Buckets[0] ⊇ BreakLowerNonSqueeze = Σ BreakDepthLower
//	BreakDepthUpper[3] = StrongBreakUpper，BreakDepthLower[3] = StrongBreakLower
type MarketBollPoint struct {
	Date           string `json:"date"` // YYYY-MM-DD
	TradeDate      int    `json:"trade_date"`
	SampleCount    int    `json:"sample_count"` // 当日有效样本数，所有占比的分母
	Buckets        [6]int `json:"buckets"`
	AboveMidCount  int    `json:"above_mid_count"` // 站上中轨（上三档）家数
	NewBreakUpper  int    `json:"new_break_upper"` // 当日新增破上轨家数
	NewBreakLower  int    `json:"new_break_lower"` // 当日新增破下轨家数
	ExpandingCount int    `json:"expanding_count"` // BBW 较前一日扩大（开口扩大）家数
	SqueezeCount   int    `json:"squeeze_count"`   // BBW < 阈值（波动率挤压）家数

	// 非挤压破轨：剔除 BBW < MarketBollSqueezeThreshold 的样本，避免 Squeeze 下 %B 分母塌缩造成的假破轨。
	BreakUpperNonSqueeze int `json:"break_upper_nonsqueeze"`
	BreakLowerNonSqueeze int `json:"break_lower_nonsqueeze"`
	// 破轨深度阶梯：非挤压破轨样本按超轨幅度分 4 档（切点见 Params.BreakDepthEdges）。
	// 仅统计非挤压样本，故 Σ = BreakUpperNonSqueeze / BreakLowerNonSqueeze。
	BreakDepthUpper [4]int `json:"break_depth_upper"`
	BreakDepthLower [4]int `json:"break_depth_lower"`
	// 强破轨 = 阶梯末档（极端）：%B > 1.5 / %B < -0.5，即超轨半个带宽以上（|z|>4σ）。
	StrongBreakUpper int `json:"strong_break_upper"`
	StrongBreakLower int `json:"strong_break_lower"`

	BBWP10 float64 `json:"bbw_p10"`
	BBWP25 float64 `json:"bbw_p25"`
	BBWP50 float64 `json:"bbw_p50"`
	BBWP75 float64 `json:"bbw_p75"`
	BBWP90 float64 `json:"bbw_p90"`
}

// MarketBollResult 查询结果
type MarketBollResult struct {
	StartDate string            `json:"start_date"`
	EndDate   string            `json:"end_date"`
	PoolCount int               `json:"pool_count"` // 过滤后的股票池总数（含退市前历史）
	Params    MarketBollParams  `json:"params"`
	Items     []MarketBollPoint `json:"items"`
}

// ========== 数据源（可注入，便于单测） ==========

// MarketBollDataSource 全市场 BOLL 统计所需的最小数据访问集合
type MarketBollDataSource interface {
	LatestTradeDate() (int, error)
	TradeDates(endDate, limit int) ([]int, error)
	CloseSeries(startDate, endDate int, codes []string) ([]db.DailyCloseRow, error)
	Stocks() ([]model.Stock, error)
}

type dbMarketBollSource struct{}

func (dbMarketBollSource) LatestTradeDate() (int, error) { return db.GetLatestDailyKlineDate() }
func (dbMarketBollSource) TradeDates(endDate, limit int) ([]int, error) {
	return db.FindDailyTradeDatesBefore(endDate, limit)
}
func (dbMarketBollSource) CloseSeries(startDate, endDate int, codes []string) ([]db.DailyCloseRow, error) {
	return db.FindDailyCloseSeries(startDate, endDate, codes)
}
func (dbMarketBollSource) Stocks() ([]model.Stock, error) { return db.LoadMarketStockPool() }

// MarketBollService 全市场 BOLL 宏观统计服务
type MarketBollService struct {
	src MarketBollDataSource
}

func NewMarketBollService() *MarketBollService {
	return &MarketBollService{src: dbMarketBollSource{}}
}

// NewMarketBollServiceWithSource 使用自定义数据源创建服务（单测 / 未来落表版复用）
func NewMarketBollServiceWithSource(src MarketBollDataSource) *MarketBollService {
	return &MarketBollService{src: src}
}

// Query 计算 [start, end] 区间内每个交易日的全市场 BOLL 横截面聚合。
func (s *MarketBollService) Query(ctx context.Context, q MarketBollQuery) (*MarketBollResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	days := q.Days
	if days <= 0 {
		days = MarketBollDefaultDays
	}
	if days > MarketBollMaxDays {
		return nil, fmt.Errorf("观察窗口最多 %d 个交易日，当前 %d", MarketBollMaxDays, days)
	}
	codes, err := normalizeMarketBollCodes(q.Codes)
	if err != nil {
		return nil, err
	}
	boards, err := normalizeMarketBollBoards(q.Boards)
	if err != nil {
		return nil, err
	}

	params := MarketBollParams{
		BollN:     technical.BollDefaultN,
		BollK:     technical.BollDefaultK,
		MinKlines: technical.BollMinKlines,
		Adjust:    "qfq",
		ExcludeST: !q.IncludeST,
		Boards:    boards,
		Codes:     codes,
		BucketEdges: []float64{
			0,
			MarketBollEdgeLower,
			MarketBollEdgeMid,
			MarketBollEdgeUpper,
			1,
		},
		SqueezeThreshold: MarketBollSqueezeThreshold,
		StrongBreakUpper: MarketBollStrongBreakUpper,
		StrongBreakLower: MarketBollStrongBreakLower,
		BreakDepthEdges: []float64{
			0,
			MarketBollBreakDepthEdge1,
			MarketBollBreakDepthEdge2,
			MarketBollBreakDepthEdge3,
		},
	}
	empty := func() *MarketBollResult {
		return &MarketBollResult{Params: params, Items: []MarketBollPoint{}}
	}

	// 1. 结束日期：用户指定或最新交易日
	endDate := 0
	if q.End != "" {
		endDate, err = parseMarketBollDate(q.End)
		if err != nil {
			return nil, err
		}
	} else {
		endDate, err = s.src.LatestTradeDate()
		if err != nil {
			return nil, fmt.Errorf("获取最新交易日失败: %w", err)
		}
	}
	if endDate <= 0 {
		return empty(), nil // daily_kline 无数据
	}

	startDate := 0
	if q.Start != "" {
		startDate, err = parseMarketBollDate(q.Start)
		if err != nil {
			return nil, err
		}
		if startDate > endDate {
			return nil, fmt.Errorf("起始日期不能晚于结束日期")
		}
	}

	// 2. 交易日历：一次取回「最大观察窗口 + 预热」的日期，确定输出轴与预热起点
	calendar, err := s.src.TradeDates(endDate, MarketBollMaxDays+MarketBollWarmupDays+10)
	if err != nil {
		return nil, err
	}
	if len(calendar) == 0 {
		return empty(), nil
	}
	axis := marketBollAxis(calendar, startDate, endDate, days)
	if len(axis) == 0 {
		return empty(), nil
	}
	queryStart := marketBollQueryStart(calendar, axis)

	// 3. 股票池：板块 / 自定义代码 / ST 过滤（含退市股，逐日按退市日期再过滤）
	stocks, err := s.src.Stocks()
	if err != nil {
		return nil, err
	}
	pool, err := buildMarketBollPool(stocks, MarketBollQuery{
		Boards: boards, Codes: codes, IncludeST: q.IncludeST,
	})
	if err != nil {
		return nil, err
	}

	// 4. 一次批量取数（自定义代码时用 IN 减少传输；全池时由内存按 pool 过滤）
	rows, err := s.src.CloseSeries(queryStart, endDate, codes)
	if err != nil {
		return nil, err
	}
	series := buildMarketBollSeries(rows, pool)

	// 5. 按交易日汇入聚合桶
	items := aggregateMarketBoll(series, axis, technical.BollMinKlines)

	return &MarketBollResult{
		StartDate: db.FormatTradeDate(axis[0]),
		EndDate:   db.FormatTradeDate(axis[len(axis)-1]),
		PoolCount: len(pool),
		Params:    params,
		Items:     items,
	}, nil
}

// ========== 参数与日期处理 ==========

func parseMarketBollDate(s string) (int, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return 0, fmt.Errorf("日期 %q 格式错误，应为 YYYY-MM-DD", s)
	}
	return t.Year()*10000 + int(t.Month())*100 + t.Day(), nil
}

func normalizeMarketBollCodes(in []string) ([]string, error) {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		c := strings.TrimSpace(raw)
		if c == "" {
			continue
		}
		if len(c) != 6 {
			return nil, fmt.Errorf("股票代码 %q 应为 6 位纯数字", c)
		}
		if _, err := strconv.Atoi(c); err != nil {
			return nil, fmt.Errorf("股票代码 %q 应为 6 位纯数字", c)
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	if len(out) > marketBollMaxCodes {
		return nil, fmt.Errorf("自定义代码最多 %d 个，当前 %d 个", marketBollMaxCodes, len(out))
	}
	return out, nil
}

var marketBollValidBoards = map[string]bool{
	model.BoardMain:    true,
	model.BoardSME:     true,
	model.BoardChiNext: true,
	model.BoardStar:    true,
	model.BoardBSE:     true,
}

func normalizeMarketBollBoards(in []string) ([]string, error) {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		b := strings.ToLower(strings.TrimSpace(raw))
		if b == "" {
			continue
		}
		if !marketBollValidBoards[b] {
			return nil, fmt.Errorf("不支持的板块: %s", b)
		}
		if !seen[b] {
			seen[b] = true
			out = append(out, b)
		}
	}
	return out, nil
}

// marketBollAxis 从升序交易日历中确定输出轴。
// startDate > 0 时取 [startDate, endDate] 内的交易日，否则取末尾 days 个；超长时截断保留最近的部分。
func marketBollAxis(calendar []int, startDate, endDate, days int) []int {
	var axis []int
	if startDate > 0 {
		for _, d := range calendar {
			if d >= startDate && d <= endDate {
				axis = append(axis, d)
			}
		}
	} else {
		if len(calendar) > days {
			axis = append(axis, calendar[len(calendar)-days:]...)
		} else {
			axis = append(axis, calendar...)
		}
	}
	if len(axis) > MarketBollMaxDays {
		axis = axis[len(axis)-MarketBollMaxDays:]
	}
	return axis
}

// marketBollQueryStart 输出首日往前推预热交易日，作为批量取数起点。
// 历史数据不足预热长度时回退到日历最早日期（首日样本会相应减少）。
func marketBollQueryStart(calendar, axis []int) int {
	if len(calendar) == 0 || len(axis) == 0 {
		return 0
	}
	idx := sort.SearchInts(calendar, axis[0])
	warm := idx - MarketBollWarmupDays
	if warm < 0 {
		warm = 0
	}
	return calendar[warm]
}

// ========== 股票池过滤 ==========

type marketBollStockMeta struct {
	DelistDate string // "" 或 YYYY-MM-DD
}

// isSTStockName 按当前股票简称判断 ST（含 *ST / ST 前缀）。
// 注意：stocks.Name 是当前简称，回溯历史时无法反映当期戴帽/摘帽状态；
// 后续如将名称变更固化到 stock_daily_snapshot，可替换为按日快照判断。
func isSTStockName(name string) bool {
	return strings.Contains(strings.ToUpper(name), "ST")
}

func buildMarketBollPool(stocks []model.Stock, q MarketBollQuery) (map[string]marketBollStockMeta, error) {
	boardSet := make(map[string]bool, len(q.Boards)+1)
	for _, b := range q.Boards {
		boardSet[b] = true
		if b == model.BoardMain {
			boardSet[model.BoardSME] = true // 中小板已并入主板
		}
	}
	codeSet := make(map[string]bool, len(q.Codes))
	for _, c := range q.Codes {
		codeSet[c] = true
	}

	pool := make(map[string]marketBollStockMeta, len(stocks))
	for _, st := range stocks {
		if len(boardSet) > 0 && !boardSet[st.ListingBoard] {
			continue
		}
		if len(codeSet) > 0 && !codeSet[st.Code] {
			continue
		}
		if !q.IncludeST && isSTStockName(st.Name) {
			continue
		}
		pool[st.Code] = marketBollStockMeta{DelistDate: st.DelistDate}
	}
	return pool, nil
}

// ========== 分组与 BOLL 计算 ==========

type marketBollStockSeries struct {
	Code       string
	DelistDate string
	Dates      []int
	PercentB   []float64
	BBW        []float64
}

// buildMarketBollSeries 按股票代码分组（依赖 DAO 的排序保证），一次算出整段 %B / BBW 序列。
// 不合法收盘价（<=0）直接丢弃，避免污染中轨与带宽。
func buildMarketBollSeries(rows []db.DailyCloseRow, pool map[string]marketBollStockMeta) []marketBollStockSeries {
	out := make([]marketBollStockSeries, 0, len(pool))
	var cur *marketBollStockSeries
	var closes []float64

	flush := func() {
		if cur == nil || len(closes) == 0 {
			return
		}
		r := technical.BuildBOLLSeries(closes, technical.BollDefaultN, technical.BollDefaultK)
		cur.PercentB = r.PercentB
		cur.BBW = r.BandWidth
		out = append(out, *cur)
	}

	for i := range rows {
		row := &rows[i]
		meta, ok := pool[row.StockCode]
		if !ok || row.Close <= 0 {
			continue
		}
		if cur == nil || row.StockCode != cur.Code {
			flush()
			cur = &marketBollStockSeries{Code: row.StockCode, DelistDate: meta.DelistDate}
			closes = make([]float64, 0, 128)
		}
		cur.Dates = append(cur.Dates, row.TradeDate)
		closes = append(closes, float64(row.Close)/100.0) // 分 → 元
	}
	flush()
	return out
}

// ========== 横截面聚合 ==========

// bucketOfPercentB %B 六档分桶（索引与 MarketBollPoint.Buckets 一致）。
// 内边界取 ±1σ（0.25 / 0.75），硬锚点为 0（−2σ 下轨）、0.5（中轨）、1（+2σ 上轨）。
func bucketOfPercentB(b float64) int {
	switch {
	case b < 0:
		return 0
	case b < MarketBollEdgeLower:
		return 1
	case b < MarketBollEdgeMid:
		return 2
	case b < MarketBollEdgeUpper:
		return 3
	case b <= 1:
		return 4
	default:
		return 5
	}
}

// breakDepthBucket 按「超轨幅度」把破轨样本分入 4 档，返回索引 0~3。
//
//	excess = %B − 1（破上轨）或 −%B（破下轨），恒 > 0。
//	切点 0.1 / 0.25 / 0.5：前 3 档右闭，第 3 档（极端）为 excess > 0.5，
//	恰与 StrongBreakUpper/Lower 等价。容差用于吸收 b−1 的浮点误差。
func breakDepthBucket(excess float64) int {
	switch {
	case excess <= MarketBollBreakDepthEdge1+marketBollDepthEpsilon:
		return 0
	case excess <= MarketBollBreakDepthEdge2+marketBollDepthEpsilon:
		return 1
	case excess <= MarketBollBreakDepthEdge3+marketBollDepthEpsilon:
		return 2
	default:
		return 3
	}
}

// percentile 对已升序切片做线性插值分位数；空切片返回 0（JSON 不接受 NaN）。
func percentile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := p * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

type marketBollDayAccum struct {
	Buckets              [6]int
	NewBreakUpper        int
	NewBreakLower        int
	ExpandingCount       int
	SqueezeCount         int
	BreakUpperNonSqueeze int
	BreakLowerNonSqueeze int
	BreakDepthUpper      [4]int
	BreakDepthLower      [4]int
	BBW                  []float64
}

// aggregateMarketBoll 把每只股票的全序列 %B / BBW 按交易日汇入聚合桶。
// 逐股票单遍扫描，输出轴之外的日期（预热段）不参与统计。
func aggregateMarketBoll(stocks []marketBollStockSeries, axis []int, minKlines int) []MarketBollPoint {
	axisIndex := make(map[int]int, len(axis))
	for i, d := range axis {
		axisIndex[d] = i
	}
	acc := make([]marketBollDayAccum, len(axis))

	for i := range stocks {
		st := &stocks[i]
		for j, date := range st.Dates {
			ai, ok := axisIndex[date]
			if !ok {
				continue // 预热段或区间外
			}
			if j+1 < minKlines {
				continue // K线不足 33 根不统计
			}
			if st.DelistDate != "" && st.DelistDate <= db.FormatTradeDate(date) {
				continue // 该日已退市，不纳入分母（避免生存者偏差）
			}
			if j >= len(st.PercentB) || j >= len(st.BBW) {
				continue
			}
			b, w := st.PercentB[j], st.BBW[j]
			if math.IsNaN(b) || math.IsNaN(w) || math.IsInf(b, 0) || math.IsInf(w, 0) {
				continue
			}

			a := &acc[ai]
			bucket := bucketOfPercentB(b)
			a.Buckets[bucket]++
			isSqueeze := w < MarketBollSqueezeThreshold
			if isSqueeze {
				a.SqueezeCount++
			}
			a.BBW = append(a.BBW, w)

			// 破轨衍生计数只取非挤压样本：BBW 极小时 %B 的分母 4σ 塌缩，
			// 微小价格波动即可造成假破轨 / 假强破轨，需单独给出可信口径。
			// 样本仍保留在 Buckets 与分母中，sample_count = ΣBuckets 不变。
			if !isSqueeze {
				switch bucket {
				case 5:
					a.BreakUpperNonSqueeze++
					a.BreakDepthUpper[breakDepthBucket(b-1)]++
				case 0:
					a.BreakLowerNonSqueeze++
					a.BreakDepthLower[breakDepthBucket(-b)]++
				}
			}

			// 与前一日比较：新增破轨 / 带宽开口扩大。
			// 要求前一日同样满足 K线足量，且不落在 NaN 处。
			if j >= minKlines {
				pb, pw := st.PercentB[j-1], st.BBW[j-1]
				if !math.IsNaN(pb) && !math.IsNaN(pw) && !math.IsInf(pb, 0) && !math.IsInf(pw, 0) {
					if b > 1 && pb <= 1 {
						a.NewBreakUpper++
					}
					if b < 0 && pb >= 0 {
						a.NewBreakLower++
					}
					if w > pw {
						a.ExpandingCount++
					}
				}
			}
		}
	}

	points := make([]MarketBollPoint, len(axis))
	for i, date := range axis {
		a := &acc[i]
		sort.Float64s(a.BBW)
		sample := 0
		for _, c := range a.Buckets {
			sample += c
		}
		points[i] = MarketBollPoint{
			Date:                 db.FormatTradeDate(date),
			TradeDate:            date,
			SampleCount:          sample,
			Buckets:              a.Buckets,
			AboveMidCount:        a.Buckets[3] + a.Buckets[4] + a.Buckets[5],
			NewBreakUpper:        a.NewBreakUpper,
			NewBreakLower:        a.NewBreakLower,
			ExpandingCount:       a.ExpandingCount,
			SqueezeCount:         a.SqueezeCount,
			BreakUpperNonSqueeze: a.BreakUpperNonSqueeze,
			BreakLowerNonSqueeze: a.BreakLowerNonSqueeze,
			BreakDepthUpper:      a.BreakDepthUpper,
			BreakDepthLower:      a.BreakDepthLower,
			// 强破轨直接取阶梯末档，保证两处口径恒等
			StrongBreakUpper: a.BreakDepthUpper[3],
			StrongBreakLower: a.BreakDepthLower[3],
			BBWP10:           percentile(a.BBW, 0.10),
			BBWP25:           percentile(a.BBW, 0.25),
			BBWP50:           percentile(a.BBW, 0.50),
			BBWP75:           percentile(a.BBW, 0.75),
			BBWP90:           percentile(a.BBW, 0.90),
		}
	}
	return points
}
