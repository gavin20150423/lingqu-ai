package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (s *Server) handleGetNotificationConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	config, err := s.adminStore.GetNotificationConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "notification config unavailable")
		return
	}
	writeJSON(w, http.StatusOK, sanitizeNotificationConfig(config))
}

func (s *Server) handlePutNotificationConfig(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	var config NotificationConfigDTO
	if err := decodeJSON(r, &config); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	config = normalizeNotificationConfig(config)
	existing, err := s.adminStore.GetNotificationConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "notification config unavailable")
		return
	}
	config = preserveMaskedNotificationSecrets(config, existing)
	if err := validateNotificationConfig(config); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.adminStore.SaveNotificationConfig(r.Context(), config); err != nil {
		writeError(w, http.StatusServiceUnavailable, "notification config unavailable")
		return
	}
	writeJSON(w, http.StatusOK, sanitizeNotificationConfig(config))
}

func (s *Server) handleTestNotification(w http.ResponseWriter, r *http.Request) {
	if s.adminStore == nil {
		writeError(w, http.StatusServiceUnavailable, "admin store is not configured")
		return
	}
	config, err := s.adminStore.GetNotificationConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "notification config unavailable")
		return
	}
	message := NotificationMessage{
		Title: "SubPilot 测试通知",
		Body: strings.Join([]string{
			"这是一条测试消息，用于验证 Bark / 钉钉 / 邮箱推送配置。",
			"如果你收到这条消息，说明消息推送通道已经可以使用。",
			"触发时间：" + time.Now().Format("2006-01-02 15:04:05"),
		}, "\n"),
	}
	now := time.Now().Unix()
	result := NotificationTestResultDTO{Success: true, Message: "测试通知已发送"}
	if err := s.notifier.Send(r.Context(), config, message); err != nil {
		result.Success = false
		result.Message = err.Error()
	}
	config.LastTestTime = now
	config.LastTestSucceeded = result.Success
	config.LastTestMessage = result.Message
	_ = s.adminStore.SaveNotificationConfig(r.Context(), config)
	if !result.Success {
		writeJSON(w, http.StatusBadGateway, result)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func validateNotificationConfig(config NotificationConfigDTO) error {
	if config.BarkEnabled && (config.BarkServerURL == "" || config.BarkDeviceKey == "") {
		return fmt.Errorf("请填写 Bark Server URL 和 Device Key")
	}
	if config.DingTalkEnabled && config.DingTalkWebhook == "" {
		return fmt.Errorf("钉钉 Webhook 必填")
	}
	if config.EmailEnabled && (config.SMTPHost == "" || config.SMTPPort <= 0 || config.EmailFrom == "" || len(splitEmailRecipients(config.EmailRecipients)) == 0) {
		return fmt.Errorf("邮箱 SMTP 服务器、端口、发件人和收件人必填")
	}
	return nil
}

func preserveMaskedNotificationSecrets(next, existing NotificationConfigDTO) NotificationConfigDTO {
	if next.BarkDeviceKey == "" {
		next.BarkDeviceKey = existing.BarkDeviceKey
	}
	if next.DingTalkSecret == "" {
		next.DingTalkSecret = existing.DingTalkSecret
	}
	if next.SMTPPassword == "" {
		next.SMTPPassword = existing.SMTPPassword
	}
	return next
}

func (s *Server) maybeSendLowBalanceAlert(ctx context.Context, account ChannelBalanceAccountDTO, now int64) (bool, string) {
	if !shouldSendLowBalanceAlert(account, now) {
		return false, ""
	}
	config, err := s.adminStore.GetNotificationConfig(ctx)
	if err != nil {
		return false, "加载通知配置失败：" + err.Error()
	}
	if p, ok := ctx.Value(manualBalanceKey{}).(*ManualBalancePolicy); ok &&
		(p == nil || p.AllowAlerts == nil || !p.AllowAlerts(config)) {
		return false, "通知地址未授权"
	}
	claimed, err := claimMergedAlert(ctx, s.adminStore, fmt.Sprintf("balance:%d", account.ID), now)
	if err != nil {
		return false, "检查告警合并状态失败：" + err.Error()
	}
	if !claimed {
		return false, "相同告警已合并"
	}
	message := lowBalanceNotificationMessage(account)
	if err := s.notifier.Send(ctx, config, message); err != nil {
		return false, "余额不足提醒发送失败：" + err.Error()
	}
	if err := s.adminStore.MarkChannelBalanceAlertSent(ctx, account.ID, now); err != nil {
		return true, "提醒已发送，但冷却时间保存失败：" + err.Error()
	}
	return true, "余额不足提醒已发送"
}

func shouldSendLowBalanceAlert(account ChannelBalanceAccountDTO, now int64) bool {
	convertedBalance := ConvertedChannelBalance(account.Balance, account.BalanceExchangeRate)
	if !account.Enabled || !account.AlertEnabled || account.Threshold <= 0 || convertedBalance >= account.Threshold {
		return false
	}
	cooldownHours := normalizeBalanceAlertCooldown(account.AlertCooldownHours)
	if account.LastAlertTime <= 0 {
		return true
	}
	return now-account.LastAlertTime >= int64(cooldownHours)*3600
}

func lowBalanceNotificationMessage(account ChannelBalanceAccountDTO) NotificationMessage {
	contact := contactDescription(account)
	exchangeRate := account.BalanceExchangeRate
	if exchangeRate <= 0 {
		exchangeRate = 1
	}
	convertedBalance := ConvertedChannelBalance(account.Balance, exchangeRate)
	lines := []string{
		"账户：" + account.Name,
		"类型：" + strings.ToUpper(account.Type),
		fmt.Sprintf("折算余额：%.4f %s", convertedBalance, account.Unit),
		fmt.Sprintf("上游余额：%.4f %s（汇率 1:%.4f）", account.Balance, account.Unit, exchangeRate),
		fmt.Sprintf("提醒阈值：%.4f %s", account.Threshold, account.Unit),
		"上游地址：" + account.BaseURL,
	}
	if contact != "" {
		lines = append(lines, "上游联系人："+contact)
	}
	if account.RechargeURL != "" {
		lines = append(lines, "充值地址："+account.RechargeURL)
	}
	lines = append(lines, "请尽快充值或切换上游，避免用户请求失败。")
	return NotificationMessage{
		Title: "SubPilot 余额不足提醒",
		Body:  strings.Join(lines, "\n"),
		URL:   account.RechargeURL,
	}
}

func contactDescription(account ChannelBalanceAccountDTO) string {
	if account.ContactInfo == "" {
		return ""
	}
	label := map[string]string{
		"wechat":   "微信",
		"qq":       "QQ",
		"telegram": "飞机",
	}[account.ContactChannel]
	if label == "" {
		return account.ContactInfo
	}
	return label + " " + account.ContactInfo
}
