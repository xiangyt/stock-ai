package eastmoney

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"stock-ai/internal/adapter"
	"stock-ai/internal/adapter/helpers"
)

// ========== 指数日线 ==========

// indexSecIDs 指数代码 → 东方财富 secid。
//
// 仅登记同花顺 zs_ 接口未覆盖、需要由东财提供的指数：
// 同花顺对 000985 返回 404，而东财 push2his 有完整历史日线。
// 其余 4 个指数（上证/深成/沪深300/创业板指）仍走原 ths 链路。
var indexSecIDs = map[string]string{
	adapter.IndexCSIAll: "1.000985", // 中证全指（上交所行情，market=1）
}

// IndexSecID 返回指数对应的东方财富 secid；未登记的指数返回错误。
func IndexSecID(code string) (string, error) {
	secid, ok := indexSecIDs[code]
	if !ok {
		return "", fmt.Errorf("unsupported index code for eastmoney: %s", code)
	}
	return secid, nil
}

// GetIndexDailyKLine 获取指数日K线（按时间区间，日期升序）。
//
// 与同花顺按年拆分不同，东财 push2his 支持 beg/end 一次取全区间。
// 指数没有除权除息，adjType 参数保留仅为满足适配器接口签名，固定按不复权请求。
// 返回价格单位为分（与 StockPriceDaily 约定一致）。
func (a *Adapter) GetIndexDailyKLine(_ context.Context, code string, startTime, endTime time.Time, _ string) ([]adapter.StockPriceDaily, error) {
	secid, err := IndexSecID(code)
	if err != nil {
		return nil, err
	}
	if startTime.After(endTime) {
		return nil, fmt.Errorf("invalid time range: %s > %s", startTime.Format(time.DateOnly), endTime.Format(time.DateOnly))
	}

	params := url.Values{
		"fields1": {"f1,f2,f3,f4,f5,f6"},
		"fields2": {"f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61"},
		"beg":     {startTime.Format("20060102")},
		"end":     {endTime.Format("20060102")},
		"ut":      {"fa5fd1943c7b386f172d6893dbfba10b"},
		"rtntype": {"6"},
		"secid":   {secid},
		"klt":     {KLineTypeDaily},
		"fqt":     {adapter.AdjNone},
		"cb":      {fmt.Sprintf("jsonp%d", time.Now().UnixMilli())},
	}
	requestURL := "https://push2his.eastmoney.com/api/qt/stock/kline/get?" + params.Encode()

	body, err := a.makeGetRequest(requestURL, "https://quote.eastmoney.com/")
	if err != nil {
		return nil, fmt.Errorf("拉取指数%s日线失败: %w", code, err)
	}

	var response KLineResponse
	if err := json.Unmarshal([]byte(extractJSONP(body)), &response); err != nil {
		return nil, fmt.Errorf("解析指数%s日线失败: %w", code, err)
	}
	if response.RC != 0 || response.Data.Klines == nil {
		return nil, fmt.Errorf("东财指数%s日线返回空数据(rc=%d)", code, response.RC)
	}

	return parseIndexKLines(code, response.Data.Klines, startTime, endTime), nil
}

// parseIndexKLines 解析并过滤东财指数日线字符串，纯函数便于单测。
//
// 单行格式（11 字段）：日期,开盘,收盘,最高,最低,成交量,成交额,振幅,涨跌幅,涨跌额,换手率
// 价格字段单位为元，转换为分；指数不使用成交量/成交额/涨跌额，置 0 避免单位语义混淆。
func parseIndexKLines(code string, lines []string, startTime, endTime time.Time) []adapter.StockPriceDaily {
	start := startTime.Format(time.DateOnly)
	end := endTime.Format(time.DateOnly)

	result := make([]adapter.StockPriceDaily, 0, len(lines))
	for _, line := range lines {
		fields := strings.Split(line, ",")
		if len(fields) < 5 {
			continue
		}
		date := normalizeIndexDate(fields[0])
		if date == "" || date < start || date > end {
			continue
		}
		result = append(result, adapter.StockPriceDaily{
			Code:  code,
			Date:  date,
			Open:  helpers.ParsePriceToCents(fields[1]),
			Close: helpers.ParsePriceToCents(fields[2]),
			High:  helpers.ParsePriceToCents(fields[3]),
			Low:   helpers.ParsePriceToCents(fields[4]),
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Date < result[j].Date })
	return result
}

// normalizeIndexDate 把 YYYYMMDD / YYYY-MM-DD 统一为 YYYY-MM-DD；非法输入返回空串。
func normalizeIndexDate(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 8 && strings.IndexByte(s, '-') < 0 {
		return s[:4] + "-" + s[4:6] + "-" + s[6:8]
	}
	if len(s) == 10 && s[4] == '-' && s[7] == '-' {
		return s
	}
	return ""
}
