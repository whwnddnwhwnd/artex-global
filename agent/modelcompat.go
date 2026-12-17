package agent

import (
	"context"
	"iter"
	"strings"

	"github.com/Autumn-27/norma/llm"
)

// 모델별 요청 호환 처리.
//
// 요청 본문은 norma 가 만들고 thinking.type 값을 그대로 보낸다. 그런데 최신 Claude
// 모델은 예전 요청 값 일부를 400 으로 거부한다.
//   - thinking {type:"enabled"} 는 budget_tokens 없이는 어느 Anthropic 모델에서도
//     유효하지 않고, 4.6 이후 모델에서 사고를 켜는 값은 "adaptive" 다.
//   - Claude Opus 5.5 / Sonnet 5.5 / Fable / Mythos 는 사고를 끌 수 없어
//     {type:"disabled"} 가 400 이다. Opus 5 / Haiku 5.5 는 effort xhigh·max 에서만 400.
//   - Opus 4.7 이후 모델은 temperature 등 샘플링 값을 보내면 400 이다.
// 이 파일은 provider 를 만들 때와 요청을 보낼 때 이런 값을 모델에 맞게 바꾼다.
// 다른 형식(OpenAI 호환)은 건드리지 않는다.

// anthropicAlwaysThinks 는 thinking "disabled" 를 거부하는(사고를 끌 수 없는)
// Anthropic 모델인지 판단한다. 게이트웨이·클라우드 접두어(anthropic., us.anthropic.
// 등)가 붙은 이름도 맞도록 포함 여부로 본다.
func anthropicAlwaysThinks(model, effort string) bool {
	m := strings.ToLower(model)
	for _, id := range []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-fable", "claude-mythos"} {
		if strings.Contains(m, id) {
			return true
		}
	}
	// Opus 5 와 Haiku 5.5 는 disabled 를 effort high 이하에서만 받는다.
	if e := strings.ToLower(strings.TrimSpace(effort)); e == "xhigh" || e == "max" {
		for _, id := range []string{"claude-opus-5", "claude-haiku-5-5"} {
			if strings.Contains(m, id) {
				return true
			}
		}
	}
	return false
}

// normalizeAnthropicThinking 은 profile 에 저장된 thinking.type 을 모델이 받는 값으로
// 바꾼다. "enabled" 는 "adaptive" 로, 사고를 끌 수 없는 모델에서는 빈 값·"disabled"
// 도 "adaptive" 로 바꾼다(빈 값이면 norma 가 이전 턴의 thinking 블록을 지워 대화
// 기록이 바뀌므로, 사고가 항상 켜지는 모델에서는 명시적으로 adaptive 를 보낸다).
func normalizeAnthropicThinking(model, effort, thinking string) string {
	t := strings.ToLower(strings.TrimSpace(thinking))
	if t == "enabled" {
		return "adaptive"
	}
	if anthropicAlwaysThinks(model, effort) && (t == "" || t == "disabled") {
		return "adaptive"
	}
	return thinking
}

// alwaysThinkingMinTokens 는 사고를 끌 수 없는 모델에서 "사고 끔"으로 보내던 짧은
// 보조 호출(요약·판정)의 출력 상한 하한이다. 사고가 상한을 다 써 버려 답이 비는
// 일을 막는다.
const alwaysThinkingMinTokens = 16000

// compatProvider 는 Anthropic 형식 요청을 모델에 맞게 고친 뒤 원래 provider 로 넘긴다.
type compatProvider struct {
	inner  llm.Provider
	model  string
	effort string
}

func wrapModelCompat(p llm.Provider, c Config) llm.Provider {
	if p == nil || c.Format != llm.FormatAnthropic {
		return p
	}
	return &compatProvider{inner: p, model: c.Model, effort: c.ReasoningEffort}
}

func (p *compatProvider) adjust(req llm.CompletionRequest) llm.CompletionRequest {
	// Opus 4.7 이후 모델은 샘플링 값을 거부하고, 새 API 버전은 모든 모델에서
	// 거부한다. 판정 호출의 temperature 0 은 결정성을 위한 보조 값이라 뺀다.
	req.Temperature = nil
	switch strings.ToLower(strings.TrimSpace(req.Thinking)) {
	case "enabled":
		req.Thinking = "adaptive"
	case "disabled":
		if anthropicAlwaysThinks(p.model, p.effort) {
			// 빈 값이면 profile 설정(이 모델에서는 adaptive)을 따른다.
			req.Thinking = ""
			if req.MaxTokens > 0 && req.MaxTokens < alwaysThinkingMinTokens {
				req.MaxTokens = alwaysThinkingMinTokens
			}
		}
	}
	return req
}

func (p *compatProvider) Stream(ctx context.Context, req llm.CompletionRequest) iter.Seq2[llm.StreamEvent, error] {
	return p.inner.Stream(ctx, p.adjust(req))
}

func (p *compatProvider) Complete(ctx context.Context, req llm.CompletionRequest) (llm.Message, string, llm.Usage, error) {
	return p.inner.Complete(ctx, p.adjust(req))
}
