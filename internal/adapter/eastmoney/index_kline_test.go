package eastmoney

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"stock-ai/internal/adapter"
)

func TestIndexSecID(t *testing.T) {
	got, err := IndexSecID(adapter.IndexCSIAll)
	require.NoError(t, err)
	assert.Equal(t, "1.000985", got)

	_, err = IndexSecID(adapter.IndexSH000001)
	assert.Error(t, err, "前 4 个指数仍由 ths 提供，不应在东财登记")
	_, err = IndexSecID("999999")
	assert.Error(t, err)
}

func TestNormalizeIndexDate(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"2021-11-01", "2021-11-01"},
		{"20211101", "2021-11-01"},
		{" 2026-01-05 ", "2026-01-05"},
		{"", ""},
		{"2021/11/01", ""},
		{"202111", ""},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, normalizeIndexDate(c.in), "输入 %q", c.in)
	}
}

func TestParseIndexKLines(t *testing.T) {
	start := time.Date(2021, 11, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2021, 11, 3, 0, 0, 0, 0, time.UTC)

	// 东财返回顺序通常为升序，这里故意打乱以验证排序；并混入区间外/非法行。
	lines := []string{
		"20211103,5750.00,5760.50,5770.00,5740.00,100,200,1.10,0.18,10.20,0.90",
		"20211101,5717.77,5752.86,5778.25,5704.64,721021911,1117243179008.00,1.28,0.22,12.57,1.02",
		"20211102,5752.94,5700.12,5760.00,5690.00,100,200,1.10,-0.92,-52.74,0.90",
		"20211104,1,2,3,4,5,6,7,8,9,10",     // 区间外
		"bad,line",                          // 字段不足
		"invalid-date,1,2,3,4,5,6,7,8,9,10", // 非法日期
	}

	got := parseIndexKLines(adapter.IndexCSIAll, lines, start, end)
	require.Len(t, got, 3)

	assert.Equal(t, "2021-11-01", got[0].Date)
	assert.Equal(t, "2021-11-02", got[1].Date)
	assert.Equal(t, "2021-11-03", got[2].Date)

	// 价格单位：元 → 分
	assert.Equal(t, int64(571777), got[0].Open)
	assert.Equal(t, int64(575286), got[0].Close)
	assert.Equal(t, int64(577825), got[0].High)
	assert.Equal(t, int64(570464), got[0].Low)
	assert.Equal(t, int64(576050), got[2].Close)

	for _, k := range got {
		assert.Equal(t, adapter.IndexCSIAll, k.Code)
		// 指数不使用成交量/成交额/涨跌额，保持零值以免单位语义歧义
		assert.Zero(t, k.Volume)
		assert.Zero(t, k.Amount)
		assert.Zero(t, k.Change)
	}
}

func TestParseIndexKLines_Empty(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	assert.Empty(t, parseIndexKLines(adapter.IndexCSIAll, nil, start, end))
	assert.Empty(t, parseIndexKLines(adapter.IndexCSIAll, []string{"short"}, start, end))
}
