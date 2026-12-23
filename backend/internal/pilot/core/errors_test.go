package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"
)

func TestClassifyErrorAccountAndTransientFailures(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		message    string
		want       ErrorType
	}{
		{"invalid key", 401, "Invalid API key", ErrAuthError},
		{"forbidden", 403, "access forbidden", ErrAuthError},
		{"rate limit", 429, "rate limit exceeded", ErrRateLimited},
		{"auth unavailable", 503, "auth_unavailable: no auth available", ErrAuthError},
		{"concurrency", 500, "Concurrency limit exceeded for account", ErrConcurrencyLimited},
		{"usage limit", 429, "The usage limit has been reached", ErrQuotaExhausted},
		{"temporary unavailable", 502, "Upstream service temporarily unavailable", ErrOverloaded},
		{"gateway timeout", 504, "bad response status code 504", ErrOverloaded},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyError(ErrorInput{StatusCode: tt.statusCode, Message: tt.message})
			if got != tt.want {
				t.Fatalf("ClassifyError() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestClassifyErrorTreatsUserBadRequestsAsClientError(t *testing.T) {
	cases := []ErrorInput{
		{
			StatusCode: 403,
			Message:    "Request blocked by upstream content policy",
		},
		{
			StatusCode: 403,
			Code:       "content_policy_violation",
			Message:    "request rejected",
		},
		{
			StatusCode: 400,
			Message:    "The image data you provided does not represent a valid image. Please check your input and try again.",
		},
		{
			StatusCode: 400,
			Message:    "context_length_exceeded: maximum context length is 128000 tokens",
		},
		{
			StatusCode: 422,
			Message:    "unsupported parameter: response_format",
		},
		{
			StatusCode: 502,
			Message:    "Your input exceeds the context window of this model. Please adjust your input and try again.",
		},
	}

	for _, input := range cases {
		if got := ClassifyError(input); got != ErrClientError {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrClientError)
		}
	}
}

func TestClassifyErrorTreatsWrappedModelCapabilityFailuresAsModelErrors(t *testing.T) {
	cases := []ErrorInput{
		{
			StatusCode: 400,
			Message:    "The 'gpt-5.3-codex-spark' model is not supported when using Codex with a ChatGPT account.",
		},
		{
			StatusCode: 503,
			Code:       "internal_server_error",
			Message:    "auth_unavailable: no auth available (providers=codex, model=gpt-5.3-codex-spark)",
		},
		{
			StatusCode: 503,
			Message:    "unknown provider for model gpt-5.6-terra",
		},
		{
			StatusCode: 503,
			Message:    "No available channel for model gpt-5.5 under group 郭总",
		},
		{
			StatusCode: 503,
			Code:       "model_unavailable",
			Message:    "model temporarily unavailable",
		},
	}

	for _, input := range cases {
		if got := ClassifyError(input); got != ErrModelError {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrModelError)
		}
	}
}

func TestClassifyErrorKeepsGenericNoAuthAvailableAsAccountFailure(t *testing.T) {
	input := ErrorInput{StatusCode: 503, Message: "auth_unavailable: no auth available"}
	if got := ClassifyError(input); got != ErrAuthError {
		t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrAuthError)
	}
}

func TestClassifyErrorKeepsAccountFaultsAboveGenericClientErrors(t *testing.T) {
	cases := []struct {
		input ErrorInput
		want  ErrorType
	}{
		{input: ErrorInput{StatusCode: 400, Message: "insufficient quota"}, want: ErrQuotaExhausted},
		{input: ErrorInput{StatusCode: 400, Message: "invalid api key"}, want: ErrAuthError},
		{input: ErrorInput{StatusCode: 429, Message: "rate limit exceeded"}, want: ErrRateLimited},
		{input: ErrorInput{StatusCode: 404, Message: "model not found"}, want: ErrModelError},
	}

	for _, tc := range cases {
		if got := ClassifyError(tc.input); got != tc.want {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", tc.input, got, tc.want)
		}
	}
}

// 死连接（复用的 keep-alive 连接已被对端关闭）产生的错误必须归到网络类，
// 否则探测不会重试，账号会被记成"探测失败"，但它其实只是连接过期。
func TestClassifyErrorTreatsTransportLevelFailuresAsNetworkErrors(t *testing.T) {
	cases := []ErrorInput{
		{Message: "EOF"},
		{Message: "Get \"https://api.example.com/v1/models\": EOF"},
		{Message: "unexpected EOF"},
		{Message: "read tcp 10.0.0.1:1234->10.0.0.2:443: read: connection reset by peer"},
		{Message: "write tcp 10.0.0.1:1234->10.0.0.2:443: write: broken pipe"},
		{Message: "dial tcp: lookup api.example.com on 127.0.0.53:53: no such host"},
		{Message: "http2: server sent GOAWAY and closed the connection"},
		{Message: "use of closed network connection"},
	}
	for _, input := range cases {
		if got := ClassifyError(input); got != ErrNetworkError {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrNetworkError)
		}
	}
}

// 传输层的收口不能盖过调用方主动断开：客户端取消仍然是"调用方行为"，
// 绝不能因此降级一个正在正常服务的账号。
func TestClassifyErrorKeepsClientAbortAboveTransportLevelFailures(t *testing.T) {
	cases := []ErrorInput{
		{StatusCode: 499, Message: "EOF"},
		{Message: "context canceled: read tcp 10.0.0.1:1234->10.0.0.2:443: connection reset by peer"},
		{Message: "request canceled by client: broken pipe"},
	}
	for _, input := range cases {
		if got := ClassifyError(input); got != ErrClientCanceled {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrClientCanceled)
		}
	}
}

// EOF 必须按"结尾标记"匹配而不是子串：业务文案里夹着 "eof" 三个字母
// （例如 homeoffice）不能被当成连接故障，否则会把真实业务错误洗成网络抖动。
func TestClassifyErrorDoesNotMatchEOFInsideBusinessCopy(t *testing.T) {
	input := ErrorInput{StatusCode: 400, Message: "the homeoffice plan does not include this feature"}
	if got := ClassifyError(input); got == ErrNetworkError {
		t.Fatalf("ClassifyError(%+v) = %s, must not be treated as a transport failure", input, got)
	}
	if got := ClassifyError(input); got != ErrClientError {
		t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrClientError)
	}
}

// opaqueTransportMessage 刻意写成"光看文案判断不出是连接问题"的样子。
// 结构化判定的价值就在这里：只要 Cause 是断连，文案再含糊也该归到网络类，
// 否则上游换了措辞、或者中间件自己包了一层错误，健康账号就会被记成探测失败。
const opaqueTransportMessage = "upstream returned no data"

func TestClassifyErrorUsesStructuredCauseForTransportFailures(t *testing.T) {
	cases := []struct {
		name  string
		cause error
	}{
		{name: "bare eof", cause: io.EOF},
		{name: "unexpected eof", cause: io.ErrUnexpectedEOF},
		{name: "eof wrapped by an opaque error", cause: fmt.Errorf("%s: %w", opaqueTransportMessage, io.EOF)},
		{name: "connection reset", cause: syscall.ECONNRESET},
		{name: "connection refused", cause: syscall.ECONNREFUSED},
		{name: "broken pipe", cause: syscall.EPIPE},
		{name: "closed network connection", cause: net.ErrClosed},
		{name: "dns failure", cause: &net.DNSError{Err: "server misbehaving", Name: "api.example.com"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := ErrorInput{Message: opaqueTransportMessage, Cause: tc.cause}
			if got := ClassifyError(input); got != ErrNetworkError {
				t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrNetworkError)
			}
		})
	}
}

func TestClassifyErrorUsesStructuredCauseForTimeouts(t *testing.T) {
	cases := []struct {
		name  string
		cause error
	}{
		{name: "context deadline", cause: context.DeadlineExceeded},
		{name: "wrapped deadline", cause: fmt.Errorf("%s: %w", opaqueTransportMessage, context.DeadlineExceeded)},
		{name: "net timeout", cause: timeoutError{}},
		{name: "dns timeout", cause: &net.DNSError{Err: "i/o timeout", Name: "api.example.com", IsTimeout: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := ErrorInput{Message: opaqueTransportMessage, Cause: tc.cause}
			if got := ClassifyError(input); got != ErrTimeout {
				t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrTimeout)
			}
		})
	}
}

// 调用方主动断开在结构化判定里同样是"关于调用方的陈述"，不能降级账号。
func TestClassifyErrorUsesStructuredCauseForClientCancel(t *testing.T) {
	cases := []struct {
		name  string
		cause error
	}{
		{name: "context canceled", cause: context.Canceled},
		{name: "wrapped cancel", cause: fmt.Errorf("%s: %w", opaqueTransportMessage, context.Canceled)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := ErrorInput{Message: opaqueTransportMessage, Cause: tc.cause}
			if got := ClassifyError(input); got != ErrClientCanceled {
				t.Fatalf("ClassifyError(%+v) = %s, want %s", input, got, ErrClientCanceled)
			}
		})
	}
}

// 结构化判定只是"多一层证据"，不能盖过上游明确给出的业务信号：
// 上游回了 429 / 401 / 配额耗尽，就仍然按账号侧语义记账。
func TestClassifyErrorKeepsUpstreamSignalsAboveStructuredCause(t *testing.T) {
	cases := []struct {
		input ErrorInput
		want  ErrorType
	}{
		{input: ErrorInput{StatusCode: 429, Message: "rate limit exceeded", Cause: io.EOF}, want: ErrRateLimited},
		{input: ErrorInput{StatusCode: 401, Message: "invalid api key", Cause: io.EOF}, want: ErrAuthError},
		{input: ErrorInput{StatusCode: 400, Message: "insufficient quota", Cause: io.EOF}, want: ErrQuotaExhausted},
		{input: ErrorInput{StatusCode: 499, Message: "client closed request", Cause: io.EOF}, want: ErrClientCanceled},
	}
	for _, tc := range cases {
		if got := ClassifyError(tc.input); got != tc.want {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", tc.input, got, tc.want)
		}
	}
}

// 没有 Cause 时行为必须与改动前逐字节一致：老调用点只传字符串，不受影响。
func TestClassifyErrorIsUnchangedWhenCauseIsNil(t *testing.T) {
	cases := []struct {
		input ErrorInput
		want  ErrorType
	}{
		{input: ErrorInput{Message: opaqueTransportMessage}, want: ErrUnknown},
		{input: ErrorInput{Message: "EOF"}, want: ErrNetworkError},
		{input: ErrorInput{Message: "context deadline exceeded"}, want: ErrTimeout},
	}
	for _, tc := range cases {
		if got := ClassifyError(tc.input); got != tc.want {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", tc.input, got, tc.want)
		}
	}
}

// ErrorKindCause 是给"只有字符串的调用方"开的结构化入口：网关上报失败时用
// error_kind 说明这是连接层问题 / 超时 / 调用方主动断开，等价于我们手上直接
// 拿到了对应的 error 对象。未知或空取值必须返回 nil，让老调用方行为不变。
func TestErrorKindCauseMapsHintsToStructuredCauses(t *testing.T) {
	networkKinds := []string{"network", "network_error", "transport", "transport_error", "eof", "connection", "connection_lost", " NETWORK "}
	for _, kind := range networkKinds {
		input := ErrorInput{Message: opaqueTransportMessage, Cause: ErrorKindCause(kind)}
		if got := ClassifyError(input); got != ErrNetworkError {
			t.Fatalf("kind %q => %s, want %s", kind, got, ErrNetworkError)
		}
	}
	for _, kind := range []string{"timeout", "deadline", "deadline_exceeded"} {
		input := ErrorInput{Message: opaqueTransportMessage, Cause: ErrorKindCause(kind)}
		if got := ClassifyError(input); got != ErrTimeout {
			t.Fatalf("kind %q => %s, want %s", kind, got, ErrTimeout)
		}
	}
	for _, kind := range []string{"client_canceled", "client_cancelled", "canceled", "cancelled", "client_abort", "client_aborted", "client_closed"} {
		input := ErrorInput{Message: opaqueTransportMessage, Cause: ErrorKindCause(kind)}
		if got := ClassifyError(input); got != ErrClientCanceled {
			t.Fatalf("kind %q => %s, want %s", kind, got, ErrClientCanceled)
		}
	}
	for _, kind := range []string{"", "   ", "unknown", "quota_exhausted", "definitely-not-a-kind"} {
		if cause := ErrorKindCause(kind); cause != nil {
			t.Fatalf("ErrorKindCause(%q) = %v, want nil", kind, cause)
		}
		// 没有提示时，无法从纯文案判断的连接错误仍然保持原样（unknown）。
		input := ErrorInput{Message: opaqueTransportMessage, Cause: ErrorKindCause(kind)}
		if got := ClassifyError(input); got != ErrUnknown {
			t.Fatalf("kind %q => %s, want %s (legacy behavior)", kind, got, ErrUnknown)
		}
	}
}

// 提示只是"多一层证据"：上游明确给出的业务信号（429 / 401 / 配额耗尽 /
// 499）优先级更高，不能被 error_kind 覆盖。
func TestErrorKindCauseDoesNotOverrideUpstreamSignals(t *testing.T) {
	cases := []struct {
		input ErrorInput
		want  ErrorType
	}{
		{input: ErrorInput{StatusCode: 429, Message: "rate limit exceeded", Cause: ErrorKindCause("network")}, want: ErrRateLimited},
		{input: ErrorInput{StatusCode: 401, Message: "invalid api key", Cause: ErrorKindCause("network")}, want: ErrAuthError},
		{input: ErrorInput{StatusCode: 400, Message: "insufficient quota", Cause: ErrorKindCause("network")}, want: ErrQuotaExhausted},
		{input: ErrorInput{StatusCode: 499, Message: "client closed request", Cause: ErrorKindCause("network")}, want: ErrClientCanceled},
	}
	for _, tc := range cases {
		if got := ClassifyError(tc.input); got != tc.want {
			t.Fatalf("ClassifyError(%+v) = %s, want %s", tc.input, got, tc.want)
		}
	}
}

// timeoutError 是只实现 net.Error 的自定义超时错误，用来证明结构化判定
// 不依赖 *url.Error 这类具体类型。
type timeoutError struct{}

func (timeoutError) Error() string   { return opaqueTransportMessage }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }
