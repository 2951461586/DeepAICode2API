package deepai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
)

// laneGuessAhead 是车道探测向上猜测的步数（上游可能先抬车道再发客户端）。
const laneGuessAhead = 6

// laneCandidates 返回车道探测序列：编译期默认值优先，其次向上猜更新的车道，
// 最后用旧车道兜底。
//
// 顺序不能反过来：探测必须从编译期车道开始试，避免上游宽容旧车道时把网关钉在旧值。
func laneCandidates() []string {
	base, err := strconv.Atoi(LaneVersion)
	if err != nil {
		return []string{LaneVersion}
	}
	out := make([]string, 0, laneGuessAhead+base)
	for lane := base; lane <= base+laneGuessAhead; lane++ {
		out = append(out, strconv.Itoa(lane))
	}
	for lane := base - 1; lane >= 2; lane-- {
		out = append(out, strconv.Itoa(lane))
	}
	return out
}

// DetectLane 用 /models 探测可用的车道版本。
//
// 2026-11-14 起 /models 要求 Api-Key，探测需带账号凭据；命中即写回 Client，
// 后续请求自动带新车道；全部候选失败时返回最后一个错误。
func (c *Client) DetectLane(ctx context.Context, acct *Account) (string, error) {
	var lastErr error
	for _, lane := range laneCandidates() {
		ok, err := c.laneWorks(ctx, lane, acct)
		if ok {
			c.SetLane(lane)
			return lane, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("所有候选车道都被上游拒绝（426）")
	}
	return "", lastErr
}

// laneWorks 用候选车道请求一次 /models（只有 2xx 算通过）。
func (c *Client) laneWorks(ctx context.Context, lane string, acct *Account) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ModelURL(PathModels), nil)
	if err != nil {
		return false, err
	}
	c.commonHeaders(req, acct)
	req.Header.Set(HeaderLane, lane) // 覆盖成待测值
	resp, err := c.do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode/100 == 2, nil
}
