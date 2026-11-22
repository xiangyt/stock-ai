package db

import (
	"fmt"

	"stock-ai/internal/model"
)

// ========== 全市场 BOLL 宏观统计 — 批量取数 DAO ==========
// 设计目标：一次 SQL 取回整个区间的收盘价，避免「每股每天各查 250 根K线」的 N×M 次往返。
// 只 SELECT stock_code / trade_date / close 三列，按 (stock_code, trade_date) 升序便于流式分组。

// DailyCloseRow 全市场批量取数的最小行结构。
// Close 单位：分（与 daily_kline.close 一致），调用方按 /100 转为元。
type DailyCloseRow struct {
	StockCode string `gorm:"column:stock_code" json:"stock_code"`
	TradeDate int    `gorm:"column:trade_date" json:"trade_date"` // YYYYMMDD
	Close     int    `gorm:"column:close" json:"close"`           // 分
}

// FindDailyTradeDatesBefore 取 <= endDate 的最近 limit 个交易日，返回升序（YYYYMMDD）。
// endDate <= 0 时不加上界，limit <= 0 时不限制条数。
// 用于确定输出交易日轴，并向前扩展 BOLL 预热窗口。
func FindDailyTradeDatesBefore(endDate, limit int) ([]int, error) {
	var desc []int
	q := GetDB().Table(model.DailyKline{}.TableName()).
		Distinct("trade_date").
		Order("trade_date DESC")
	if endDate > 0 {
		q = q.Where("trade_date <= ?", endDate)
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	if err := q.Pluck("trade_date", &desc).Error; err != nil {
		return nil, fmt.Errorf("查询交易日历失败: %w", err)
	}

	asc := make([]int, len(desc))
	for i, d := range desc {
		asc[len(desc)-1-i] = d
	}
	return asc, nil
}

// FindDailyCloseSeries 批量取 [startDate, endDate] 区间内的全市场日K收盘价。
// codes 非空时按 IN 过滤（自定义股票池场景）；为空时取全市场，由 service 层按股票池规则过滤。
// 结果按 stock_code ASC, trade_date ASC 排序。
func FindDailyCloseSeries(startDate, endDate int, codes []string) ([]DailyCloseRow, error) {
	var rows []DailyCloseRow
	q := GetDB().Table(model.DailyKline{}.TableName()).
		Select("stock_code, trade_date, close").
		Where("trade_date BETWEEN ? AND ?", startDate, endDate)
	if len(codes) > 0 {
		q = q.Where("stock_code IN ?", codes)
	}
	if err := q.Order("stock_code ASC, trade_date ASC").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("批量查询收盘价序列失败: %w", err)
	}
	return rows, nil
}

// LoadMarketStockPool 加载股票池基础信息（含已退市股票，供历史区间回溯，避免生存者偏差）。
// 仅取过滤所需列；排除 B 股（深B 20xxxx / 沪B 90xxxx），与 LoadAllStockCodes 口径一致。
func LoadMarketStockPool() ([]model.Stock, error) {
	var stocks []model.Stock
	err := GetDB().Model(&model.Stock{}).
		Select("code", "name", "listing_board", "delist_date").
		Where("code NOT LIKE '20%' AND code NOT LIKE '90%'").
		Scan(&stocks).Error
	if err != nil {
		return nil, fmt.Errorf("加载股票池失败: %w", err)
	}
	return stocks, nil
}
