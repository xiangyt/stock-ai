package adapter

import (
	"context"
	"time"
)

// DataSource 数据源接口，所有数据源适配器必须实现此接口
// 对齐 stock 项目的 DataCollector 接口
type DataSource interface {
	// 基础信息
	Name() string        // Name 数据源标识名 (eastmoney/tonghuashun)
	DisplayName() string // DisplayName 显示名称
	Type() string        // Type 类型: web_crawl/api/sdk/mock

	// 连接管理
	Init(config map[string]interface{}) error // Init 初始化配置
	TestConnection(ctx context.Context) error // 测试连接可用性
	Close() error                             // 关闭连接/清理资源

	// 股票列表
	GetStockList(ctx context.Context) ([]StockBasic, error)               // 获取A股股票列表
	GetStockDetail(ctx context.Context, code string) (*StockBasic, error) // 获取股票详情（含发行价、发行PE等）

	// K线数据 - 多周期支持
	// adjType: 复权类型, 使用 AdjQFQ(前复权)/AdjNone(不复权)/AdjBQQ(后复权)
	GetDailyKLine(ctx context.Context, code, adjType string) ([]StockPriceDaily, error)     // 日K线
	GetWeeklyKLine(ctx context.Context, code, adjType string) ([]StockPriceDaily, error)    // 周K线
	GetMonthlyKLine(ctx context.Context, code, adjType string) ([]StockPriceDaily, error)   // 月K线
	GetQuarterlyKLine(ctx context.Context, code, adjType string) ([]StockPriceDaily, error) // 季K线
	GetYearlyKLine(ctx context.Context, code, adjType string) ([]StockPriceDaily, error)    // 年K线

	// 指数K线 - 同花顺 v4 接口
	// code: 使用 IndexSH000001 / IndexSZ399001 / IndexHS300 / IndexSH399006 等常量
	// startTime / endTime: 时间区间，跨年会自动按年拆分并发请求后合并
	// adjType: 复权类型（指数一般用 AdjNone）
	GetIndexDailyKLine(ctx context.Context, code string, startTime, endTime time.Time, adjType string) ([]StockPriceDaily, error)

	// 实时数据
	GetTodayData(ctx context.Context, code string) (*StockPriceDaily, error)       // 当日数据
	GetThisWeekData(ctx context.Context, code string) (*StockPriceDaily, error)    // 本周数据
	GetThisMonthData(ctx context.Context, code string) (*StockPriceDaily, error)   // 本月数据
	GetThisQuarterData(ctx context.Context, code string) (*StockPriceDaily, error) // 本季数据
	GetThisYearData(ctx context.Context, code string) (*StockPriceDaily, error)    // 本年数据

	// Intraday 分时数据
	GetIntraday(ctx context.Context, code string) (*IntradayData, error)

	// 财务数据
	GetPerformanceReports(ctx context.Context, code string) ([]PerformanceReport, error)     // 业绩报表列表
	GetLatestPerformanceReport(ctx context.Context, code string) (*PerformanceReport, error) // 最新业绩报表
	GetShareholderCounts(ctx context.Context, code string) ([]ShareholderCount, error)       // 股东户数列表
	GetLatestShareholderCount(ctx context.Context, code string) (*ShareholderCount, error)   // 最新股东户数

	// 股本变动
	GetShareChanges(ctx context.Context, code string) ([]ShareChange, error) // 历年股本变动

	// 机构持仓
	GetInstitutionalHoldings(ctx context.Context, code string) ([]InstitutionalHolding, error) // 机构持仓历史

	// 分红历史
	GetDividendHistory(ctx context.Context, code string) ([]DividendHistory, error) // 分红历史列表

	// 名称变更（since: 增量拉取起始日期 YYYY-MM-DD，空串=全量）
	GetNameChanges(ctx context.Context, code string, since string) ([]NameChange, error) // 名称变更历史

	// 配额与状态
	GetQuotaInfo() QuotaInfo // 配额信息
}

// StockBasic 股票基本信息（静态不变数据，来自F10基本资料接口 RPT_F10_BASIC_ORGINFO）
type StockBasic struct {
	Code          string  `json:"code"`           // 股票代码 002475
	Name          string  `json:"name"`           // 股票简称 立讯精密
	FullName      string  `json:"full_name"`      // 公司全称 立讯精密工业股份有限公司
	FullNameEn    string  `json:"full_name_en"`   // 英文名称 Luxshare Precision Industry Co., Ltd.
	FormerName    string  `json:"former_name"`    // 曾用名
	Exchange      string  `json:"exchange"`       // 交易所 SSE/SZSE/BSE
	ListingBoard  string  `json:"listing_board"`  // 板块 main/chinext/star/bse
	ListDate      string  `json:"list_date"`      // 上市日期 2010-09-15
	FoundDate     string  `json:"found_date"`     // 成立日期 2004-05-24
	SecurityType  string  `json:"security_type"`  // 证券类型 深交所主板A股
	Industry      string  `json:"industry"`       // 行业 制造业-计算机、通信和其他电子设备制造业
	Sector        string  `json:"sector"`         // 细分行业(东财分类) 电子设备-消费电子设备-消费电子设备
	Province      string  `json:"province"`       // 所在省份 广东
	Address       string  `json:"address"`        // 公司地址
	RegAddress    string  `json:"reg_address"`    // 注册地址
	RegCapital    float64 `json:"reg_capital"`    // 注册资本(万元) 728598.4811
	EmpNum        int     `json:"emp_num"`        // 员工人数 278103
	President     string  `json:"president"`      // 董事长 王来春
	LegalPerson   string  `json:"legal_person"`   // 法人代表 王来春
	Secretary     string  `json:"secretary"`      // 董秘 肖云兮
	OrgTel        string  `json:"org_tel"`        // 联系电话
	OrgEmail      string  `json:"org_email"`      // 联系邮箱
	OrgWeb        string  `json:"org_web"`        // 公司网址
	OrgProfile    string  `json:"org_profile"`    // 公司简介
	BusinessScope string  `json:"business_scope"` // 经营范围
	MainBusiness  string  `json:"main_business"`  // 主营业务
	ActualHolder  string  `json:"actual_holder"`  // 实际控制人 王来春,王来胜
	Currency      string  `json:"currency"`       // 货币单位 人民币

	// ========== IPO 发行信息 (来自 RPT_PCF10_ORG_ISSUEINFO) ==========
	IssuePrice      float64 `json:"issue_price"`       // 发行价(元) 28.8
	IssuePE         float64 `json:"issue_pe"`          // 发行市盈率(倍) 72
	ParValue        float64 `json:"par_value"`         // 每股面值(元) 1
	TotalIssueNum   int64   `json:"total_issue_num"`   // 发行数量(股) 43800000
	OnlineIssueDate string  `json:"online_issue_date"` // 网上申购日期 2010-09-01
	IssueWay        string  `json:"issue_way"`         // 发行方式 网下询价配售
	Sponsor         string  `json:"sponsor"`           // 保荐机构 中信证券股份有限公司
	Underwriter     string  `json:"underwriter"`       // 主承销商 中信证券股份有限公司
}

// StockPriceDaily 价格日线（动态数据）
// 价格/金额类字段单位: 分 (cents)，避免浮点精度问题
type StockPriceDaily struct {
	Code      string  `json:"code"`
	Date      string  `json:"date"`       // 2026-04-12
	Open      int64   `json:"open"`       // 开盘价(分)
	High      int64   `json:"high"`       // 最高价(分)
	Low       int64   `json:"low"`        // 最低价(分)
	Close     int64   `json:"close"`      // 收盘价(分)
	Volume    int64   `json:"volume"`     // 成交量(股)
	Amount    int64   `json:"amount"`     // 成交额(分)
	Change    int64   `json:"change"`     // 涨跌额(分)
	ChangePct float64 `json:"change_pct"` // 涨跌幅%
	Turnover  float64 `json:"turnover"`   // 换手率%
	Pe        float64 `json:"pe"`         // 市盈率
	Pb        float64 `json:"pb"`         // 市净率
	MarketCap float64 `json:"market_cap"` // 总市值(亿)
}

// IntradayBar 分时 bar
type IntradayBar struct {
	Time   string `json:"time"`   // 时间 "09:30"
	Price  int64  `json:"price"`  // 成交价(分)
	Volume int64  `json:"volume"` // 成交量(股)
	Amount int64  `json:"amount"` // 成交额(分)
}

// MarketDepth 五档买卖盘口
// 价格单位: 分, 数量单位: 股
type MarketDepth struct {
	Ask1Price  int64 `json:"ask1_price"`  // 卖一价(分)
	Ask1Volume int64 `json:"ask1_volume"` // 卖一量(股)
	Ask2Price  int64 `json:"ask2_price"`
	Ask2Volume int64 `json:"ask2_volume"`
	Ask3Price  int64 `json:"ask3_price"`
	Ask3Volume int64 `json:"ask3_volume"`
	Ask4Price  int64 `json:"ask4_price"`
	Ask4Volume int64 `json:"ask4_volume"`
	Ask5Price  int64 `json:"ask5_price"`
	Ask5Volume int64 `json:"ask5_volume"`
	Bid1Price  int64 `json:"bid1_price"`  // 买一价(分)
	Bid1Volume int64 `json:"bid1_volume"` // 买一量(股)
	Bid2Price  int64 `json:"bid2_price"`
	Bid2Volume int64 `json:"bid2_volume"`
	Bid3Price  int64 `json:"bid3_price"`
	Bid3Volume int64 `json:"bid3_volume"`
	Bid4Price  int64 `json:"bid4_price"`
	Bid4Volume int64 `json:"bid4_volume"`
	Bid5Price  int64 `json:"bid5_price"`
	Bid5Volume int64 `json:"bid5_volume"`
}

// IntradayData 当日分时行情
type IntradayData struct {
	Code           string        `json:"code"`             // 股票代码（6位数字）
	Name           string        `json:"name"`             // 股票名称
	Date           string        `json:"date"`             // 交易日期 "2026-06-20"
	PreClose       int64         `json:"pre_close"`        // 昨日收盘价(分)
	Current        int64         `json:"current"`          // 当前价(分)
	Open           int64         `json:"open"`             // 今开(分)
	High           int64         `json:"high"`             // 最高(分)
	Low            int64         `json:"low"`              // 最低(分)
	Volume         int64         `json:"volume"`           // 成交量(股)
	Amount         int64         `json:"amount"`           // 成交额(分)
	Change         int64         `json:"change"`           // 涨跌额(分)
	ChangePct      float64       `json:"change_pct"`       // 涨跌幅%
	Turnover       float64       `json:"turnover"`         // 换手率%
	Pe             float64       `json:"pe"`               // 市盈率(TTM)
	Pb             float64       `json:"pb"`               // 市净率
	MarketCap      float64       `json:"market_cap"`       // 总市值(亿)
	FloatMarketCap float64       `json:"float_market_cap"` // 流通市值(亿)
	Amplitude      float64       `json:"amplitude"`        // 振幅%
	Depth          *MarketDepth  `json:"depth"`            // 五档买卖盘口
	Bars           []IntradayBar `json:"bars"`             // 分时 bar，按时间升序
}

// PerformanceReport 业绩报表（东财 RPT_F10_FINANCE_MAINFINADATA）
type PerformanceReport struct {
	// ========== 基本信息 ==========
	Code           string `json:"code"`             // 股票代码 002404
	SecurityName   string `json:"security_name"`    // 证券简称 嘉欣丝绸
	ReportDate     string `json:"report_date"`      // 报告期 2025-12-31（截取前10位）
	ReportType     string `json:"report_type"`      // 报告类型 年报/季报等
	ReportDateName string `json:"report_date_name"` // 报告期名称 2025年报
	Currency       string `json:"currency"`         // 货币单位 CNY
	NoticeDate     string `json:"notice_date"`      // 公告日期
	UpdateDate     string `json:"update_date"`      // 更新日期
	IsBZ           string `json:"is_bz"`            // 是否本期 IS_BZ

	// ========== 每股指标 ==========
	BasicEPS              float64 `json:"basic_eps"`                // 基本每股收益(元)
	DeductedEPS           float64 `json:"deducted_eps"`             // 扣非每股收益(元)
	DilutedEPS            float64 `json:"diluted_eps"`              // 摊薄每股收益(元)
	BVPS                  float64 `json:"bvps"`                     // 每股净资产(元)
	EquityReservePerShare float64 `json:"equity_reserve_per_share"` // 每股公积金
	UndistributedProfitPS float64 `json:"undistributed_profit_ps"`  // 每股未分配利润
	OCFPS                 float64 `json:"ocfps"`                    // 每股经营现金流(元)

	// ========== 成长能力指标 ==========
	TotalRevenue       float64 `json:"total_revenue"`         // 营业总收入(元)
	GrossProfit        float64 `json:"gross_profit"`          // 毛利润(元)
	ParentNetProfit    float64 `json:"parent_net_profit"`     // 归属净利润(元)
	DeductNetProfit    float64 `json:"deduct_net_profit"`     // 扣非净利润(元)
	RevenueYoY         float64 `json:"revenue_yoy"`           // 营业总收入同比增长(%)
	ParentNetProfitYoY float64 `json:"parent_net_profit_yoy"` // 归属净利润同比增长(%)
	DeductNetProfitYoY float64 `json:"deduct_net_profit_yoy"` // 扣非净利润同比增长(%)
	RevenueRollQoQ     float64 `json:"revenue_roll_qoq"`      // 营业总收入滚动环比增长(%)
	NetProfitRollQoQ   float64 `json:"net_profit_roll_qoq"`   // 归属净利润滚动环比增长(%)
	DeductNPTRollQoQ   float64 `json:"deduct_npt_roll_qoq"`   // 扣非净利润滚动环比增长(%)
	RevenueQoQ         float64 `json:"revenue_qoq"`           // 营业总收入环比增长(%)
	NetProfitQoQ       float64 `json:"net_profit_qoq"`        // 归属净利润环比增长(%)
	DeductNPTQoQ       float64 `json:"deduct_npt_qoq"`        // 扣非净利润环比增长(%)

	// ========== 盈利能力指标 ==========
	ROEW            float64 `json:"roe_w"`             // 净资产收益率-加权(%)
	ROEDW           float64 `json:"roe_dw"`            // 净资产收益率-扣非加权(%)
	ROA             float64 `json:"roa"`               // 总资产收益率(%)
	NetMargin       float64 `json:"net_margin"`        // 销售净利率(%)
	GrossMargin     float64 `json:"gross_margin"`      // 销售毛利率(%)
	NetProfitMargin float64 `json:"net_profit_margin"` // 净利率(%)
	ROIC            float64 `json:"roic"`              // 投资资本回报率(%)
	TaxRate         float64 `json:"tax_rate"`          // 实际税率(%)

	// ========== 收益质量指标 ==========
	ARToRevenue      float64 `json:"ar_to_revenue"`       // 应收账款/营业收入
	SaleOCFToRevenue float64 `json:"sale_ocf_to_revenue"` // 销售净现金流/营业收入
	OCFToRevenue     float64 `json:"ocf_to_revenue"`      // 经营净现金流/营业收入

	// ========== 财务风险指标 ==========
	CurrentRatio     float64 `json:"current_ratio"`     // 流动比率
	QuickRatio       float64 `json:"quick_ratio"`       // 速动比率
	CashFlowRatio    float64 `json:"cash_flow_ratio"`   // 现金流比率
	DebtRatio        float64 `json:"debt_ratio"`        // 资产负债率(%)
	EquityMultiplier float64 `json:"equity_multiplier"` // 权益乘数
	DebtEquityRatio  float64 `json:"debt_equity_ratio"` // 产权比率
	Liability        float64 `json:"liability"`         // 总负债(元)

	// ========== 营运能力指标 ==========
	TotalAssetTurnoverDays float64 `json:"total_asset_turnover_days"` // 总资产周转天数(天)
	InvTurnoverDays        float64 `json:"inv_turnover_days"`         // 存货周转天数(天)
	ARTurnoverDays         float64 `json:"ar_turnover_days"`          // 应收账款周转天数(天)
	PayableTurnoverDays    float64 `json:"payable_turnover_days"`     // 应付账款周转天数(天)
	PrepaidTurnoverDays    float64 `json:"prepaid_turnover_days"`     // 预付款项周转天数(天)
	FixedAssetTurnover     float64 `json:"fixed_asset_turnover"`      // 固定资产周转率
	CurrentAssetTurnover   float64 `json:"current_asset_turnover"`    // 流动资产周转率
	OperateCycle           float64 `json:"operate_cycle"`             // 营运周期(天)
	GuardSpeedRatio        float64 `json:"guard_speed_ratio"`         // 速动比率(修正)
	CashRatio              float64 `json:"cash_ratio"`                // 现金比率
	InterestCoverageRatio  float64 `json:"interest_coverage_ratio"`   // 利息保障倍数
	LiquidationRatio       float64 `json:"liquidation_ratio"`         // 清算价值比率
	InterestDebtRatio      float64 `json:"interest_debt_ratio"`       // 有息负债率(%)
	FCLiabilities          float64 `json:"fc_liabilities"`            // 金融负债占比(%)

	// ========== 偿债能力指标 ==========
	CurrentAssetRatio    float64 `json:"current_asset_ratio"`     // 流动资产/总资产(%)
	NonCurrentAssetRatio float64 `json:"non_current_asset_ratio"` // 非流动资产/总资产(%)

	// ========== 现金流指标 ==========
	FCFFForward float64 `json:"fcff_forward"` // 企业自由现金流(预测)
	FCFFBack    float64 `json:"fcff_back"`    // 企业自由现金流(回溯)

	// ========== 其他 ==========
	StaffNum             int     `json:"staff_num"`              // 员工人数
	AvgTOI               float64 `json:"avg_toi"`                // 人均创收
	AvgNetProfit         float64 `json:"avg_net_profit"`         // 人均创利
	PrepaidAccountsRatio float64 `json:"prepaid_accounts_ratio"` // 预付款项/营业成本(%)
	AccountsPayableTR    float64 `json:"accounts_payable_tr"`    // 应付账款周转率
	FixedAssetTR         float64 `json:"fixed_asset_tr"`         // 固定资产周转率
}

// ShareholderCount 股东户数（东财 RPT_F10_EH_HOLDERNUM）
type ShareholderCount struct {
	Code         string `json:"code"`          // 股票代码
	SecurityCode string `json:"security_code"` // 证券代码
	SecurityName string `json:"security_name"` // 证券简称
	EndDate      string `json:"end_date"`      // 统计截止日 YYYY-MM-DD

	// ========== 核心指标 ==========
	HolderNum              int64   `json:"holder_num"`                 // 股东人数(户)
	HolderNumChangePct     float64 `json:"holder_num_change_pct"`      // 较上期变化(%)
	AvgFreeShares          int64   `json:"avg_free_shares"`            // 人均流通股(股)
	AvgFreeSharesChangePct float64 `json:"avg_free_shares_change_pct"` // 较上期变化(%)

	// ========== 筹码集中度 ==========
	HoldFocus          string  `json:"hold_focus"`            // 筹码集中度（较分散/较集中等）
	Price              float64 `json:"price"`                 // 股价(元)（对应报告期末）
	AvgHoldAmount      float64 `json:"avg_hold_amount"`       // 人均持股市值(元)
	HoldRatioTotal     float64 `json:"hold_ratio_total"`      // 十大股东持股合计(%)
	FreeHoldRatioTotal float64 `json:"free_hold_ratio_total"` // 十大流通股东持股合计(%)
}

// ShareChange 历年股本变动（对应东方财富"历年股份变动"）
type ShareChange struct {
	Code            string `json:"code"`             // 股票代码
	Date            string `json:"date"`             // 变动日期 YYYY-MM-DD
	TotalShares     int64  `json:"total_shares"`     // 总股本(股)
	LimitedShares   int64  `json:"limited_shares"`   // 流通受限股份(股)
	UnlimitedShares int64  `json:"unlimited_shares"` // 已流通股份(股)
	FloatAShares    int64  `json:"float_a_shares"`   // 已上市流通A股(股)
	ChangeReason    string `json:"change_reason"`    // 变动原因
}

// QuotaInfo 配额信息（同时作为限速器配置和运行时状态）
type QuotaInfo struct {
	DailyLimit    int        `json:"daily_limit"`     // 每日限制 (-1=无限制)
	DailyUsed     int        `json:"daily_used"`      // 已使用（运行时累计）
	RateLimit     int        `json:"rate_limit"`      // 每秒请求限制（=令牌桶速率）
	Burst         int        `json:"burst"`           // 突发容量（=令牌桶大小，默认=RateLimit）
	LastRequestAt *time.Time `json:"last_request_at"` // 上次请求时间（运行时）
}

// LimiterConfig 从 QuotaInfo 提取限速器参数
func (q *QuotaInfo) LimiterConfig() (float64, int) {
	if q.RateLimit <= 0 {
		return 10, 10 // 默认 10rps
	}
	r := float64(q.RateLimit)
	b := q.Burst
	if b <= 0 {
		b = q.RateLimit
	}
	return r, b
}

// ProgressCallback 进度回调函数
// current: 当前进度, total: 总数(0=未知), message: 进度消息
type ProgressCallback func(current, total int, message string)

// AdjType 复权类型
const (
	AdjQFQ  = "1" // 前复权 (forward adjustment)
	AdjNone = "0" // 不复权 (no adjustment)
	AdjBQQ  = "2" // 后复权 (backward adjustment)
)

// 指数代码常量（6位数字代码，各数据源通用）
const (
	IndexSH000001 = "000001" // 上证指数
	IndexSZ399001 = "399001" // 深证成指
	IndexHS300    = "000300" // 沪深300
	IndexSH399006 = "399006" // 创业板指
	IndexCSIAll   = "000985" // 中证全指（覆盖沪深全市场，作为全市场宽度的对照基准）
)

// InstitutionalHolding 机构持仓（东财 RPT_F10_MAIN_ORGHOLDDETAILS，ORG_TYPE=00 合计）
type InstitutionalHolding struct {
	Code       string `json:"code"`        // 股票代码
	ReportDate string `json:"report_date"` // 报告期 YYYYMMDD

	// ========== 核心指标 ==========
	InstitutionCount int     `json:"institution_count"` // 机构总数(家)
	TotalFreeShares  int64   `json:"total_free_shares"` // 合计持股(股) - 流通股本
	TotalMarketCap   float64 `json:"total_market_cap"`  // 合计市值(元)
	FreeShareRatio   float64 `json:"free_share_ratio"`  // 占流通股比(%)
	TotalShareRatio  float64 `json:"total_share_ratio"` // 占总股本比例(%)
	ClosePrice       float64 `json:"close_price"`       // 报告期末收盘价(元)

	// ========== 变动指标 ==========
	FreeShareChangePct float64 `json:"free_share_change_pct"` // 较上期变化(%)
	HoldingChangeRatio float64 `json:"holding_change_ratio"`  // 持股变动幅度(%)
	FreeShareChangeNum int64   `json:"free_share_change_num"` // 持仓变动数量(股)
}

// DividendHistory 分红历史（东财 RPT_F10_DIVIDEND_MAIN）
type DividendHistory struct {
	Code                 string  `json:"code"`                    // 股票代码
	SecurityCode         string  `json:"security_code"`           // 证券代码
	SecurityName         string  `json:"security_name"`           // 证券简称
	NoticeDate           string  `json:"notice_date"`             // 公告日期
	PlanProfile          string  `json:"plan_profile"`            // 分配方案(eg. 10派1.6元)
	AssignProgress       string  `json:"assign_progress"`         // 分配进度(实施方案/董事会预案)
	EquityRecordDate     string  `json:"equity_record_date"`      // 股权登记日
	ExDividendDate       string  `json:"ex_dividend_date"`        // 除权除息日
	PayCashDate          string  `json:"pay_cash_date"`           // 派息日
	IsUnassign           bool    `json:"is_unassign"`             // 是否不分配(IS_UNASSIGN=1)
	ReportDate           string  `json:"report_date"`             // 报告期(eg. 2025年报)
	AssignObject         string  `json:"assign_object"`           // 分配对象
	NewProfile           string  `json:"new_profile"`             // 最新方案(eg. 10派1.6元(含税))
	GmDecisionNoticeDate string  `json:"gm_decision_notice_date"` // 股东大会决议公告日
	AnnualReportDate     string  `json:"annual_report_date"`      // 年报披露日(DAT_YAGGR)
	TotalDividend        float64 `json:"total_dividend"`          // 总分红金额(元)
	TotalDividendA       float64 `json:"total_dividend_a"`        // A股总分红金额(元)
	ReportTime           string  `json:"report_time"`             // 报告截止时间
}

// NameChange 名称变更（东财 RPT_ORG_COURSECHANGE）
type NameChange struct {
	Code         string `json:"code"`          // 股票代码
	SecurityCode string `json:"security_code"` // 证券代码
	ChangeDate   string `json:"change_date"`   // 变更日期 YYYY-MM-DD
	SecurityName string `json:"security_name"` // 变更后名称（如 "*ST立方 → 立方退"）
	ChangeReason string `json:"change_reason"` // 变更原因（如 "进入退市整理板"）
}
