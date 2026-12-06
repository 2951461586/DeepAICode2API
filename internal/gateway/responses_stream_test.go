package gateway

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"
)

type capturedRespEvent struct {
	name string
	data map[string]any
}

// TestResponsesStreamOutputSortedByOutputIndex 守住 response.output 的顺序：
// 上游先发工具调用、后发正文时，最终 output 仍必须按 output_index 升序排列。
func TestResponsesStreamOutputSortedByOutputIndex(t *testing.T) {
	var events []capturedRespEvent
	g := NewResponsesStreamWriter("m", func(ev string, v any) {
		m, _ := v.(map[string]any)
		events = append(events, capturedRespEvent{name: ev, data: m})
	})
	g.ToolCall(0, "call_a", "a", `{"x":1}`)
	g.ToolCall(1, "call_b", "b", `{"y":2}`)
	g.TextDelta("完成")
	finalResp := g.Complete(Usage{})

	if len(g.output) != 3 {
		t.Fatalf("output = %d 项，期望 3", len(g.output))
	}
	idxs := make([]int, 0, len(g.output))
	for _, it := range g.output {
		idxs = append(idxs, it.index)
	}
	sort.Ints(idxs)
	if !slices.Equal(idxs, []int{0, 1, 2}) {
		t.Fatalf("output_index 集合 = %v，期望 [0 1 2]", idxs)
	}
	out, _ := finalResp["output"].([]any)
	types := make([]string, 0, len(out))
	for _, it := range out {
		m, _ := it.(map[string]any)
		typ, _ := m["type"].(string)
		types = append(types, typ)
	}
	want := []string{"function_call", "function_call", "message"}
	if strings.Join(types, ",") != strings.Join(want, ",") {
		t.Fatalf("输出类型顺序 = %v，期望 %v", types, want)
	}
	if events[len(events)-1].name != "response.completed" {
		t.Fatalf("最后事件 = %q，期望 response.completed", events[len(events)-1].name)
	}
}

// TestResponsesStreamLifecycle 覆盖 Created → Reasoning → TextDelta → ToolCall → Complete 与 Fail。
func TestResponsesStreamLifecycle(t *testing.T) {
	var names []string
	var last map[string]any
	g := NewResponsesStreamWriter("glm-5.3-flash", func(ev string, v any) {
		names = append(names, ev)
		last, _ = v.(map[string]any)
	})

	g.Created()
	g.Reasoning("思考")
	g.Reasoning("继续")
	g.TextDelta("你好")
	g.TextDelta("世界")
	g.ToolCall(0, "", "", `{"a":`)
	g.ToolCall(0, "", "lookup", `1}`)

	resp := g.Complete(Usage{
		PromptTokens:     10,
		CompletionTokens: 5,
		TotalTokens:      15,
		CachedTokens:     4,
		ReasoningTokens:  2,
	})
	if resp["status"] != "completed" || resp["output_text"] != "你好世界" {
		t.Fatalf("最终响应异常: status=%v output_text=%v", resp["status"], resp["output_text"])
	}
	usage, ok := resp["usage"].(map[string]any)
	if !ok || usage["total_tokens"] != 15 {
		t.Fatalf("usage 未按 Responses 形状写出: %#v", resp["usage"])
	}
	out, _ := resp["output"].([]any)
	if len(out) != 3 {
		t.Fatalf("output 项数 = %d，期望 3（reasoning + message + function_call）", len(out))
	}
	fc, _ := out[2].(map[string]any)
	if fc["name"] != "lookup" || fc["arguments"] != `{"a":1}` || !strings.HasPrefix(fc["call_id"].(string), "call_") {
		t.Fatalf("工具调用拼接异常: %#v", fc)
	}

	g.Fail(errors.New("upstream broke"))
	if names[len(names)-1] != "error" || last["message"] != "upstream broke" {
		t.Fatalf("Fail 事件异常: last=%#v", last)
	}
}
