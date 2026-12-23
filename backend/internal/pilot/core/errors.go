package core

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
)

// statusClientClosedRequest is the nginx-style status applied when the caller
// disappears before the response is written.
const statusClientClosedRequest = 499

// ErrorKindCause 把外部调用方自报的分类提示（report-failure 的 error_kind）
// 翻译成一个 ClassifyError 能结构化识别的哨兵 error。
//
// 背景：网关在上报失败时手上只有字符串，`error_message` 会丢掉错误类型，
// 一旦上游措辞不带 EOF / timeout / canceled 这些关键词，就会被落到
// ErrUnknown，既统计不准，也会把"账号其实是通的、只是连接断了"记成账号故障。
// 让调用方可以显式给出 error_kind，就等于让它把手上的 error 对象交给我们，
// 走和探测完全相同的结构化判定通道。
//
// 取值刻意收敛在三个 ClassifyError 已有明确分支的类别上，未知取值返回 nil，
// 调用方（旧版本网关）什么都不传时行为完全不变：
//
//	network / transport / eof / connection → io.EOF（传输层断连 → network_error）
//	timeout / deadline                     → context.DeadlineExceeded（→ timeout）
//	client_canceled / canceled / aborted   → context.Canceled（→ client_canceled）
//
// 注意：提示只在文案匹配不上、且没有更强的 4xx/5xx 业务信号时才起作用——
// 它被当作 Cause 参与分类，优先级和真实 error 对象一致（见 ClassifyError）。
func ErrorKindCause(kind string) error {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "network", "network_error", "transport", "transport_error", "eof", "connection", "connection_lost":
		return io.EOF
	case "timeout", "deadline", "deadline_exceeded":
		return context.DeadlineExceeded
	case "client_canceled", "client_cancelled", "canceled", "cancelled", "client_abort", "client_aborted", "client_closed":
		return context.Canceled
	default:
		return nil
	}
}

func ClassifyError(input ErrorInput) ErrorType {
	text := strings.ToLower(input.Code + " " + input.Message)

	// A client abort is a statement about the caller, not about the account.
	// 499 is unambiguous, so it wins over any message the proxy attached.
	if input.StatusCode == statusClientClosedRequest {
		return ErrClientCanceled
	}
	// 供应商的"企业池配额"文案有两个变体，都会带上 pool_quota_exhausted 这个 code：
	//   - "Enterprise pool quota is exhausted. Please add quota before retrying."（402）
	//   - "insufficient quota" / "quota exceeded"（各家措辞不同）
	// 之前只匹配后三种写法，"quota is exhausted" 漏网 → 该 402 被归成普通上游错误，
	// 于是既不进入配额硬禁用策略，也照样被反复重试。
	if containsAny(text,
		"usage limit",
		"insufficient quota",
		"quota exceeded",
		"quota is exhausted",
		"pool_quota_exhausted",
		"balance exhausted",
		// 2026-12-01：国内 new-api 系上游的余额不足措辞五花八门，此前只认英文，
		// 导致「用户额度不足 / 余额不足 / INSUFFICIENT_BALANCE」全被归成 ErrAuthError，
		// 配额挂起机制从未触发，欠费账号每 5 分钟被探一次、每轮都失败、持续吃真实流量。
		// 这里把常见的中文与下划线变体一并收口（text 已 tolower）。
		"insufficient_balance",
		"insufficient balance",
		"insufficient account balance",
		"insufficient user quota",
		"insufficient_user_quota",
		"额度不足",
		"余额不足",
		"额度已用尽",
		"余额已用尽",
		"请充值",
	) {
		return ErrQuotaExhausted
	}
	if isModelScopedRequestError(text) {
		return ErrModelError
	}
	if isContentPolicyRequestError(text) {
		return ErrClientError
	}
	if input.StatusCode == 401 ||
		input.StatusCode == 403 ||
		containsAny(text, "invalid api key", "auth_unavailable", "no auth available", "account banned", "access forbidden") {
		return ErrAuthError
	}
	if strings.Contains(text, "concurrency limit") {
		return ErrConcurrencyLimited
	}
	if input.StatusCode == 429 || strings.Contains(text, "rate limit") {
		return ErrRateLimited
	}
	// Explicit cancel markers are checked after the upstream signals above so a
	// message that also carries a real quota/auth/rate-limit signal keeps its
	// upstream meaning, and before the timeout branch because a canceled request
	// often also reports a context deadline.
	if isClientAbortRequest(text) || errors.Is(input.Cause, context.Canceled) {
		return ErrClientCanceled
	}
	if input.StatusCode == 408 || containsAny(text, "timeout", "deadline exceeded") || causeIsTimeout(input.Cause) {
		return ErrTimeout
	}
	if containsAny(text, "model not found", "model unavailable") {
		return ErrModelError
	}
	// 传输层断连和账号健康状况无关，必须在 4xx/5xx 的业务判定之前收口。
	// Go 的传输层错误经常只有一个 `EOF`：上游或中间代理把空闲的 keep-alive
	// 连接半关闭后留在池子里，复用时对端已经关闭，于是读到 EOF / broken pipe。
	// 这类消息不匹配下面任何一条规则，会落到 ErrUnknown；而探测的重试判定
	// （probe.shouldRetryProbe）只重试 timeout/network/overloaded/server 四类，
	// 于是"账号其实是通的、只是复用了死连接"会被记成一次真实探测失败，把健康
	// 账号踢进降级档——这正是"隔一会就冒一个失败"和"探测失败但其实通"的来源。
	if isTransportLevelFailure(text) || isTransportLevelCause(input.Cause) {
		return ErrNetworkError
	}
	if isClientRequestError(input.StatusCode, text) {
		return ErrClientError
	}
	if input.StatusCode == 502 ||
		input.StatusCode == 503 ||
		input.StatusCode == 504 ||
		input.StatusCode == 529 ||
		containsAny(text, "temporarily unavailable", "overloaded") {
		return ErrOverloaded
	}
	if containsAny(text, "connection reset", "dns", "tls", "network") {
		return ErrNetworkError
	}
	if input.StatusCode >= 500 {
		return ErrServerError
	}
	return ErrUnknown
}

// isTransportLevelFailure 只匹配"连接怎么了"，不匹配"上游说了什么"。
// 判断刻意保持保守：只有那些在 Go net/http 里唯一指向连接层故障的标记才会
// 命中，避免把业务错误误判成网络抖动。
func isTransportLevelFailure(text string) bool {
	trimmed := strings.TrimSpace(text)
	// Go 的 EOF 家族总是以 "eof" 结尾，例如：
	//   "eof"、"unexpected eof"、"get \"https://x/v1/chat\": eof"
	// 用后缀匹配而不是 contains("eof")，避免误伤含 "eof" 的业务文案。
	if trimmed == "eof" || strings.HasSuffix(trimmed, " eof") || strings.HasSuffix(trimmed, ":eof") {
		return true
	}
	return containsAny(trimmed,
		"unexpected eof",
		"broken pipe",
		"connection refused",
		"connection reset",
		"connection closed",
		"no such host",
		"server closed",
		"use of closed network connection",
		"transport connection broken",
		"http2: server sent goaway",
		"http2: client connection lost",
		"http2: transport received goaway",
	)
}

// isTransportLevelCause 是 isTransportLevelFailure 的结构化版本：同一个判断
// 直接作用在 error 链上，不经过字符串。
//
// 文案匹配能覆盖绝大多数情况，但有两类会漏：一是上游或中间件自定义了错误类型
// 和措辞（消息里没有 EOF 字样，errors.Is 却能看出来）；二是 Go 标准库在新版本
// 里调整了措辞。探测是低频、高价值的判定，漏一次就会把一个健康账号记为失败，
// 所以两手都做：结构化优先，文案兜底。
//
// 注意 EOF 家族要看 io.EOF / io.ErrUnexpectedEOF 而不是 syscall.EPIPE——前者
// 表示对端干净或半关闭地断了，后者是写已关闭的套接字。
func isTransportLevelCause(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EHOSTUNREACH) ||
		errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.ENETDOWN) {
		return true
	}
	// DNS 解析失败（含 "no such host"）属于网络层，账号本身没问题。
	var dnsErr *net.DNSError
	return errors.As(err, &dnsErr)
}

// causeIsTimeout 结构化识别超时：既能认出 context.DeadlineExceeded，也能认出
// 任何实现了 net.Error 且 Timeout() == true 的底层错误（*url.Error 会把
// Timeout() 透传给内层，所以 dial / TLS / 读响应的超时都能落到这里）。
func causeIsTimeout(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// isClientAbortRequest matches the transport-level markers produced when the
// caller disconnects mid-request. These must never degrade an account: the
// account may have been serving perfectly well when the client gave up.
func isClientAbortRequest(text string) bool {
	return containsAny(text,
		"context canceled",
		"context.canceled",
		"client closed request",
		"client disconnected",
		"connection closed by client",
		"client gone",
		"client aborted",
		"request canceled by client",
		"request cancelled by client",
		"operation was canceled",
		"operation canceled",
	)
}

func isContentPolicyRequestError(text string) bool {
	return containsAny(text,
		"content policy",
		"content_policy",
		"content moderation",
		"content_moderation",
	)
}

func isModelScopedRequestError(text string) bool {
	if containsAny(text,
		"model is not supported",
		"model is unsupported",
		"model not supported",
		"model_not_supported",
		"model does not support",
		"unsupported model",
		"model not found",
		"model_not_found",
		"model unavailable",
		"model_unavailable",
		"unknown provider for model",
		"no available channel for model",
	) {
		return true
	}
	return containsAny(text, "auth_unavailable", "no auth available") &&
		containsAny(text, "model=", "\"model\"", "'model'")
}

func isClientRequestError(statusCode int, text string) bool {
	if statusCode == 400 || statusCode == 404 || statusCode == 422 {
		return true
	}
	return containsAny(text,
		"bad request",
		"invalid request",
		"invalid image",
		"valid image",
		"unsupported image",
		"supported image formats",
		"context length",
		"context window",
		"context_length_exceeded",
		"maximum context",
		"token limit",
		"too many tokens",
		"input too long",
		"model does not support",
		"unsupported model",
		"unsupported parameter",
		"invalid parameter",
	)
}

func containsAny(text string, patterns ...string) bool {
	for _, pattern := range patterns {
		if strings.Contains(text, pattern) {
			return true
		}
	}
	return false
}
