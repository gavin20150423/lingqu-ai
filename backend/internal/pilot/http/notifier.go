package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

const notificationTimeout = 10 * time.Second

type NotificationMessage struct {
	Title string
	Body  string
	URL   string
}

type Notifier interface {
	Send(context.Context, NotificationConfigDTO, NotificationMessage) error
}

type HTTPNotifier struct {
	client *http.Client
}

func NewHTTPNotifier(client *http.Client) *HTTPNotifier {
	if client == nil {
		client = operationClient(notificationTimeout)
	}
	return &HTTPNotifier{client: client}
}

func (n *HTTPNotifier) Send(ctx context.Context, config NotificationConfigDTO, message NotificationMessage) error {
	config = normalizeNotificationConfig(config)
	var failures []string
	sent := 0
	if config.BarkEnabled {
		sent++
		if err := n.sendBark(ctx, config, message); err != nil {
			failures = append(failures, "Bark: "+err.Error())
		}
	}
	if config.DingTalkEnabled {
		sent++
		if err := n.sendDingTalk(ctx, config, message); err != nil {
			failures = append(failures, "钉钉: "+err.Error())
		}
	}
	if config.EmailEnabled {
		sent++
		if err := n.sendEmail(ctx, config, message); err != nil {
			failures = append(failures, "邮箱: "+err.Error())
		}
	}
	if sent == 0 {
		return errors.New("没有启用任何通知渠道")
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "；"))
	}
	return nil
}

func (n *HTTPNotifier) sendEmail(ctx context.Context, config NotificationConfigDTO, message NotificationMessage) error {
	recipients := splitEmailRecipients(config.EmailRecipients)
	if config.SMTPHost == "" || config.SMTPPort <= 0 || config.EmailFrom == "" || len(recipients) == 0 {
		return errors.New("SMTP 服务器、端口、发件人和收件人必填")
	}
	address := net.JoinHostPort(config.SMTPHost, fmt.Sprint(config.SMTPPort))
	tlsConfig := &tls.Config{ServerName: config.SMTPHost, MinVersion: tls.VersionTLS12}
	ctx, cancel := context.WithTimeout(ctx, notificationTimeout)
	defer cancel()
	conn, err := operationDial(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer func(raw net.Conn) { _ = raw.Close() }(conn)
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if config.SMTPTLSMode == "tls" {
		conn = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(conn, config.SMTPHost)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if config.SMTPTLSMode == "starttls" {
		if err := client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if config.SMTPUsername != "" {
		if err := client.Auth(smtp.PlainAuth("", config.SMTPUsername, config.SMTPPassword, config.SMTPHost)); err != nil {
			return err
		}
	}
	if err := client.Mail(config.EmailFrom); err != nil {
		return err
	}
	for _, recipient := range recipients {
		if err := client.Rcpt(recipient); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	body := strings.ReplaceAll(message.Body, "\n", "\r\n")
	if message.URL != "" {
		body += "\r\n\r\n" + message.URL
	}
	content := "From: " + config.EmailFrom + "\r\n" +
		"To: " + strings.Join(recipients, ", ") + "\r\n" +
		"Subject: " + message.Title + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + body
	if _, err := writer.Write([]byte(content)); err != nil {
		_ = writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func splitEmailRecipients(value string) []string {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })
	recipients := make([]string, 0, len(parts))
	for _, part := range parts {
		if recipient := strings.TrimSpace(part); recipient != "" {
			recipients = append(recipients, recipient)
		}
	}
	return recipients
}

func (n *HTTPNotifier) sendBark(ctx context.Context, config NotificationConfigDTO, message NotificationMessage) error {
	if config.BarkServerURL == "" || config.BarkDeviceKey == "" {
		return errors.New("请填写 Bark Server URL 和 Device Key")
	}
	endpoint := strings.TrimRight(config.BarkServerURL, "/") + "/push"
	payload := map[string]any{
		"device_key": config.BarkDeviceKey,
		"title":      message.Title,
		"body":       message.Body,
		"level":      "timeSensitive",
	}
	if config.BarkGroup != "" {
		payload["group"] = config.BarkGroup
	}
	if message.URL != "" {
		payload["url"] = message.URL
	}
	return n.postJSON(ctx, endpoint, payload, func(status int, body []byte) error {
		if status < 200 || status >= 300 {
			return fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(body)))
		}
		return nil
	})
}

func (n *HTTPNotifier) sendDingTalk(ctx context.Context, config NotificationConfigDTO, message NotificationMessage) error {
	if config.DingTalkWebhook == "" {
		return errors.New("钉钉 Webhook 必填")
	}
	endpoint, err := signedDingTalkWebhook(config.DingTalkWebhook, config.DingTalkSecret, time.Now())
	if err != nil {
		return err
	}
	text := "### " + message.Title + "\n\n" + strings.ReplaceAll(message.Body, "\n", "\n\n")
	if message.URL != "" {
		text += "\n\n[打开充值地址](" + message.URL + ")"
	}
	payload := map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"title": message.Title,
			"text":  text,
		},
	}
	return n.postJSON(ctx, endpoint, payload, func(status int, body []byte) error {
		if status < 200 || status >= 300 {
			return fmt.Errorf("HTTP %d: %s", status, strings.TrimSpace(string(body)))
		}
		var response struct {
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if err := json.Unmarshal(body, &response); err == nil && response.ErrCode != 0 {
			return fmt.Errorf("%d %s", response.ErrCode, response.ErrMsg)
		}
		return nil
	})
}

func (n *HTTPNotifier) postJSON(ctx context.Context, endpoint string, payload any, check func(int, []byte) error) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := n.client.Do(request)
	if err != nil {
		return errors.New("通知服务连接失败")
	}
	defer func() { _ = response.Body.Close() }()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return err
	}
	return check(response.StatusCode, responseBody)
}

func signedDingTalkWebhook(webhook, secret string, now time.Time) (string, error) {
	webhook = strings.TrimSpace(webhook)
	if webhook == "" {
		return "", errors.New("钉钉 Webhook 必填")
	}
	if strings.TrimSpace(secret) == "" {
		return webhook, nil
	}
	parsed, err := url.Parse(webhook)
	if err != nil {
		return "", err
	}
	timestamp := fmt.Sprintf("%d", now.UnixMilli())
	stringToSign := timestamp + "\n" + strings.TrimSpace(secret)
	mac := hmac.New(sha256.New, []byte(strings.TrimSpace(secret)))
	_, _ = mac.Write([]byte(stringToSign))
	sign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	query := parsed.Query()
	query.Set("timestamp", timestamp)
	query.Set("sign", sign)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func normalizeNotificationConfig(config NotificationConfigDTO) NotificationConfigDTO {
	config.BarkServerURL = strings.TrimRight(strings.TrimSpace(config.BarkServerURL), "/")
	config.BarkDeviceKey = strings.TrimSpace(config.BarkDeviceKey)
	config.BarkGroup = strings.TrimSpace(config.BarkGroup)
	config.DingTalkWebhook = strings.TrimSpace(config.DingTalkWebhook)
	config.DingTalkSecret = strings.TrimSpace(config.DingTalkSecret)
	config.SMTPHost = strings.TrimSpace(config.SMTPHost)
	if config.SMTPPort <= 0 {
		config.SMTPPort = 587
	}
	config.SMTPTLSMode = strings.ToLower(strings.TrimSpace(config.SMTPTLSMode))
	if config.SMTPTLSMode != "tls" && config.SMTPTLSMode != "none" {
		config.SMTPTLSMode = "starttls"
	}
	config.SMTPUsername = strings.TrimSpace(config.SMTPUsername)
	config.SMTPPassword = strings.TrimSpace(config.SMTPPassword)
	config.EmailFrom = strings.TrimSpace(config.EmailFrom)
	config.EmailRecipients = strings.TrimSpace(config.EmailRecipients)
	return config
}

func sanitizeNotificationConfig(config NotificationConfigDTO) NotificationConfigDTO {
	config = normalizeNotificationConfig(config)
	config.BarkDeviceKey = ""
	config.DingTalkSecret = ""
	config.SMTPPassword = ""
	return config
}
