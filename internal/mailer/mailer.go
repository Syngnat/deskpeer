package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

const deskpeerLogoCID = "deskpeer-logo@syngnat.top"

//go:embed deskpeer_logo.png
var deskpeerLogoPNG []byte

// Sender dispatches transactional account emails (such as registration and password reset verification codes).
type Sender interface {
	SendPasswordResetCode(ctx context.Context, toEmail, code, locale string, ttl time.Duration) error
	SendRegistrationCode(ctx context.Context, toEmail, code, locale string, ttl time.Duration) error
}

// SMTPConfig holds outbound SMTP submission settings.
type SMTPConfig struct {
	Host               string
	Port               int
	Username           string
	Password           string
	From               string
	Timeout            time.Duration
	InsecureSkipVerify bool
}

// SMTPSender sends transactional emails via STARTTLS (587 / custom ports) or
// implicit TLS / SMTPS (465).
type SMTPSender struct {
	cfg        SMTPConfig
	fromHeader string
	fromAddr   string
	fromDomain string
}

// NewSMTPSender validates cfg and constructs a ready-to-use SMTPSender.
func NewSMTPSender(cfg SMTPConfig) (*SMTPSender, error) {
	cfg.Host = strings.TrimSpace(cfg.Host)
	cfg.Username = strings.TrimSpace(cfg.Username)
	cfg.From = strings.TrimSpace(cfg.From)
	if cfg.Host == "" {
		return nil, errors.New("smtp host is required")
	}
	if hasHeaderBreak(cfg.Host) || hasHeaderBreak(cfg.From) || hasHeaderBreak(cfg.Username) {
		return nil, errors.New("smtp configuration contains invalid control characters")
	}
	if cfg.Port <= 0 {
		cfg.Port = 587
	}
	if cfg.Port > 65535 {
		return nil, errors.New("smtp port out of range")
	}
	if cfg.From == "" {
		cfg.From = cfg.Username
	}
	parsedFrom, err := mail.ParseAddress(cfg.From)
	if err != nil || strings.TrimSpace(parsedFrom.Address) == "" {
		return nil, fmt.Errorf("invalid smtp from address: %w", err)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	fromDomain := "deskpeer.local"
	if _, dom, ok := strings.Cut(parsedFrom.Address, "@"); ok && strings.TrimSpace(dom) != "" {
		fromDomain = strings.ToLower(strings.TrimSpace(dom))
	}
	return &SMTPSender{
		cfg:        cfg,
		fromHeader: parsedFrom.String(),
		fromAddr:   parsedFrom.Address,
		fromDomain: fromDomain,
	}, nil
}

func hasHeaderBreak(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

func isChineseLocale(locale string) bool {
	l := strings.ToLower(strings.TrimSpace(locale))
	return strings.HasPrefix(l, "zh")
}

func randomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(buf)
}

type verificationEmailKind uint8

const (
	verificationEmailPasswordReset verificationEmailKind = iota
	verificationEmailRegister
)

func buildPasswordResetMessage(fromHeader, fromDomain, toEmail, code, locale string, ttl time.Duration, now time.Time) ([]byte, error) {
	return buildVerificationMessage(verificationEmailPasswordReset, fromHeader, fromDomain, toEmail, code, locale, ttl, now)
}

func buildRegistrationMessage(fromHeader, fromDomain, toEmail, code, locale string, ttl time.Duration, now time.Time) ([]byte, error) {
	return buildVerificationMessage(verificationEmailRegister, fromHeader, fromDomain, toEmail, code, locale, ttl, now)
}

func buildVerificationMessage(kind verificationEmailKind, fromHeader, fromDomain, toEmail, code, locale string, ttl time.Duration, now time.Time) ([]byte, error) {
	toEmail = strings.TrimSpace(toEmail)
	code = strings.TrimSpace(code)
	if toEmail == "" || hasHeaderBreak(toEmail) || hasHeaderBreak(code) || hasHeaderBreak(fromHeader) {
		return nil, errors.New("invalid email parameters")
	}
	parsedTo, err := mail.ParseAddress(toEmail)
	if err != nil || !strings.EqualFold(parsedTo.Address, toEmail) {
		return nil, errors.New("invalid recipient email address")
	}
	minutes := int(ttl.Round(time.Minute) / time.Minute)
	if minutes <= 0 {
		minutes = 10
	}

	var subject, plainBody, htmlBody string
	requestedAt := now.UTC().Format("2006-01-02 15:04 UTC")
	zh := isChineseLocale(locale)
	switch {
	case kind == verificationEmailRegister && zh:
		subject = fmt.Sprintf("DeskPeer 注册验证码：%s", code)
		plainBody = fmt.Sprintf(
			"您好，\r\n\r\n感谢注册 DeskPeer！您正在使用邮箱 %s 创建新账号，本次一次性验证码为：%s\r\n\r\n验证码 %d 分钟内有效，仅限单次使用。DeskPeer 工作人员绝不会向您索要此验证码。如非本人操作，请直接忽略此邮件，不会创建任何账号。\r\n\r\n请求时间：%s\r\n此邮件由 DeskPeer 服务自动发送，请勿直接回复。\r\n",
			parsedTo.Address, code, minutes, requestedAt,
		)
		htmlBody = buildPasswordResetHTML(passwordResetHTMLParams{
			Lang:          "zh-CN",
			Badge:         "注册验证",
			Title:         "验证您的邮箱地址",
			Subtitle:      "完成 DeskPeer 新账号注册 · 一次性验证码",
			Intro:         "感谢注册 DeskPeer！请将下方 6 位验证码填入桌面端或移动端注册页面，完成账号创建：",
			CodeEyebrow:   "VERIFICATION CODE · 注册验证码",
			Code:          code,
			ValidityNote:  fmt.Sprintf("%d 分钟内有效 · 仅限单次使用", minutes),
			AccountLabel:  "注册邮箱",
			AccountValue:  parsedTo.Address,
			TimeLabel:     "请求时间",
			TimeValue:     requestedAt,
			SecurityNote:  "安全提示：DeskPeer 工作人员绝不会向您索要此验证码。如果这不是您本人的注册操作，请直接忽略此邮件，不会创建任何账号。",
			AutoReplyNote: "此邮件由 DeskPeer 服务自动发送，请勿直接回复。",
		})
	case kind == verificationEmailRegister:
		subject = fmt.Sprintf("Your DeskPeer sign-up code: %s", code)
		plainBody = fmt.Sprintf(
			"Hello,\r\n\r\nWelcome to DeskPeer! Use the following 6-digit verification code to verify %s and create your account:\r\n\r\n%s\r\n\r\nThis code expires in %d minutes and can only be used once. DeskPeer staff will never ask for this code. If you did not request to create an account, you can safely ignore this email.\r\n\r\nRequested: %s\r\nSent automatically by DeskPeer. Please do not reply.\r\n",
			parsedTo.Address, code, minutes, requestedAt,
		)
		htmlBody = buildPasswordResetHTML(passwordResetHTMLParams{
			Lang:          "en",
			Badge:         "Email Verification",
			Title:         "Verify your email address",
			Subtitle:      "Complete your DeskPeer registration · One-time code",
			Intro:         "Welcome to DeskPeer! Enter the 6-digit verification code below in your desktop or mobile app to create your account:",
			CodeEyebrow:   "VERIFICATION CODE",
			Code:          code,
			ValidityNote:  fmt.Sprintf("Expires in %d minutes · Single use only", minutes),
			AccountLabel:  "Account",
			AccountValue:  parsedTo.Address,
			TimeLabel:     "Requested",
			TimeValue:     requestedAt,
			SecurityNote:  "Security notice: DeskPeer will never ask you for this code. If you did not try to create an account, you can safely ignore this email.",
			AutoReplyNote: "Sent automatically by DeskPeer. Please do not reply.",
		})
	case zh:
		subject = fmt.Sprintf("DeskPeer 密码重置验证码：%s", code)
		plainBody = fmt.Sprintf(
			"您好，\r\n\r\n我们收到了重置您 DeskPeer 账号（%s）密码的请求，本次一次性验证码为：%s\r\n\r\n验证码 %d 分钟内有效，仅限单次使用。DeskPeer 工作人员绝不会向您索要此验证码。如非本人操作，请直接忽略此邮件，您的账号密码不会被修改。\r\n\r\n请求时间：%s\r\n此邮件由 DeskPeer 服务自动发送，请勿直接回复。\r\n",
			parsedTo.Address, code, minutes, requestedAt,
		)
		htmlBody = buildPasswordResetHTML(passwordResetHTMLParams{
			Lang:          "zh-CN",
			Badge:         "安全验证",
			Title:         "重置您的登录密码",
			Subtitle:      "一次性身份验证码 · 请在客户端完成验证",
			Intro:         "我们收到了重置您 DeskPeer 账号密码的请求。请将下方 6 位验证码填入桌面端或移动端密码重置页面：",
			CodeEyebrow:   "VERIFICATION CODE · 一次性验证码",
			Code:          code,
			ValidityNote:  fmt.Sprintf("%d 分钟内有效 · 仅限单次使用", minutes),
			AccountLabel:  "目标账号",
			AccountValue:  parsedTo.Address,
			TimeLabel:     "请求时间",
			TimeValue:     requestedAt,
			SecurityNote:  "安全提示：DeskPeer 工作人员绝不会向您索要此验证码。如果这不是您本人的操作，请直接忽略此邮件，您的账号密码不会被修改。",
			AutoReplyNote: "此邮件由 DeskPeer 服务自动发送，请勿直接回复。",
		})
	default:
		subject = fmt.Sprintf("Your DeskPeer password reset code: %s", code)
		plainBody = fmt.Sprintf(
			"Hello,\r\n\r\nWe received a request to reset the password for your DeskPeer account (%s). Use the following 6-digit verification code:\r\n\r\n%s\r\n\r\nThis code expires in %d minutes and can only be used once. DeskPeer staff will never ask for this code. If you did not request a password reset, you can safely ignore this email and your password will remain unchanged.\r\n\r\nRequested: %s\r\nSent automatically by DeskPeer. Please do not reply.\r\n",
			parsedTo.Address, code, minutes, requestedAt,
		)
		htmlBody = buildPasswordResetHTML(passwordResetHTMLParams{
			Lang:          "en",
			Badge:         "Security Verification",
			Title:         "Reset your password",
			Subtitle:      "One-time verification code · Complete in DeskPeer",
			Intro:         "We received a request to reset your DeskPeer account password. Enter the 6-digit verification code below in your desktop or mobile app:",
			CodeEyebrow:   "VERIFICATION CODE",
			Code:          code,
			ValidityNote:  fmt.Sprintf("Expires in %d minutes · Single use only", minutes),
			AccountLabel:  "Account",
			AccountValue:  parsedTo.Address,
			TimeLabel:     "Requested",
			TimeValue:     requestedAt,
			SecurityNote:  "Security notice: DeskPeer will never ask you for this code. If you did not request a password reset, you can safely ignore this email and your password will remain unchanged.",
			AutoReplyNote: "Sent automatically by DeskPeer. Please do not reply.",
		})
	}

	altBoundary := "dp-alt-" + randomHex(12)
	relBoundary := "dp-rel-" + randomHex(12)
	msgID := fmt.Sprintf("<%s@%s>", randomHex(16), fromDomain)

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", fromHeader)
	fmt.Fprintf(&buf, "To: %s\r\n", parsedTo.Address)
	fmt.Fprintf(&buf, "Subject: %s\r\n", mime.QEncoding.Encode("UTF-8", subject))
	fmt.Fprintf(&buf, "Date: %s\r\n", now.UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&buf, "Message-ID: %s\r\n", msgID)
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Auto-Submitted: auto-generated\r\n")
	fmt.Fprintf(&buf, "Content-Type: multipart/alternative; boundary=%q\r\n", altBoundary)
	fmt.Fprintf(&buf, "\r\n")

	fmt.Fprintf(&buf, "--%s\r\n", altBoundary)
	fmt.Fprintf(&buf, "Content-Type: text/plain; charset=UTF-8\r\n")
	fmt.Fprintf(&buf, "Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	if err := writeQuotedPrintable(&buf, plainBody); err != nil {
		return nil, err
	}
	if !bytes.HasSuffix(buf.Bytes(), []byte("\r\n")) {
		buf.WriteString("\r\n")
	}

	fmt.Fprintf(&buf, "--%s\r\n", altBoundary)
	fmt.Fprintf(&buf, "Content-Type: multipart/related; boundary=%q; type=\"text/html\"\r\n\r\n", relBoundary)

	fmt.Fprintf(&buf, "--%s\r\n", relBoundary)
	fmt.Fprintf(&buf, "Content-Type: text/html; charset=UTF-8\r\n")
	fmt.Fprintf(&buf, "Content-Transfer-Encoding: quoted-printable\r\n\r\n")
	if err := writeQuotedPrintable(&buf, htmlBody); err != nil {
		return nil, err
	}
	if !bytes.HasSuffix(buf.Bytes(), []byte("\r\n")) {
		buf.WriteString("\r\n")
	}

	if len(deskpeerLogoPNG) > 0 {
		fmt.Fprintf(&buf, "--%s\r\n", relBoundary)
		fmt.Fprintf(&buf, "Content-Type: image/png; name=\"deskpeer-logo.png\"\r\n")
		fmt.Fprintf(&buf, "Content-Transfer-Encoding: base64\r\n")
		fmt.Fprintf(&buf, "Content-ID: <%s>\r\n", deskpeerLogoCID)
		fmt.Fprintf(&buf, "Content-Disposition: inline; filename=\"deskpeer-logo.png\"\r\n\r\n")
		writeWrappedBase64(&buf, deskpeerLogoPNG)
	}
	fmt.Fprintf(&buf, "--%s--\r\n", relBoundary)
	fmt.Fprintf(&buf, "--%s--\r\n", altBoundary)

	return buf.Bytes(), nil
}

type passwordResetHTMLParams struct {
	Lang          string
	Badge         string
	Title         string
	Subtitle      string
	Intro         string
	CodeEyebrow   string
	Code          string
	ValidityNote  string
	AccountLabel  string
	AccountValue  string
	TimeLabel     string
	TimeValue     string
	SecurityNote  string
	AutoReplyNote string
}

// buildPasswordResetHTML renders DeskPeer's two-tone authority security email
// template (Stitch Style B) using strictly XSS-filter-safe email primitives:
// nested presentation tables + HTML bgcolor/align attributes + explicit CSS
// background-color (never `background:` shorthand, `<style>`, `<script>`,
// `<svg>`, `url(...)`, or external images) so QQ Mail, 163, Gmail, Apple Mail,
// Outlook, and strict enterprise gateways render it cleanly.
func buildPasswordResetHTML(p passwordResetHTMLParams) string {
	const fontStack = "Helvetica Neue, Arial, PingFang SC, Microsoft YaHei, sans-serif"
	const monoStack = "Consolas, Menlo, Monaco, Courier New, monospace"
	var b strings.Builder
	fmt.Fprintf(&b, "<!DOCTYPE html>\r\n")
	fmt.Fprintf(&b, "<html lang=\"%s\">\r\n", html.EscapeString(p.Lang))
	fmt.Fprintf(&b, "<head><meta charset=\"UTF-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1.0\"></head>\r\n")
	fmt.Fprintf(&b, "<body bgcolor=\"#faf8ff\" style=\"margin:0;padding:0;background-color:#faf8ff;font-family:%s;color:#131b2e;\">\r\n", fontStack)
	fmt.Fprintf(&b, "<table role=\"presentation\" width=\"100%%\" cellpadding=\"0\" cellspacing=\"0\" border=\"0\" bgcolor=\"#faf8ff\" style=\"width:100%%;background-color:#faf8ff;border-collapse:collapse;\">\r\n")
	fmt.Fprintf(&b, "<tr><td align=\"center\" bgcolor=\"#faf8ff\" style=\"padding:32px 16px;background-color:#faf8ff;\">\r\n")
	fmt.Fprintf(&b, "<table role=\"presentation\" width=\"100%%\" cellpadding=\"0\" cellspacing=\"0\" border=\"0\" align=\"center\" bgcolor=\"#ffffff\" style=\"width:100%%;max-width:560px;background-color:#ffffff;border:1px solid #c3c6d7;border-radius:12px;border-collapse:separate;overflow:hidden;\">\r\n")
	// 1. Dark inverse top authority header banner
	fmt.Fprintf(&b, "<tr><td bgcolor=\"#283044\" style=\"padding:26px 32px 24px 32px;background-color:#283044;color:#eef0ff;font-family:%s;\">\r\n", fontStack)
	fmt.Fprintf(&b, "<table role=\"presentation\" width=\"100%%\" cellpadding=\"0\" cellspacing=\"0\" border=\"0\" style=\"width:100%%;border-collapse:collapse;\"><tr>\r\n")
	fmt.Fprintf(&b, "<td align=\"left\" valign=\"middle\" style=\"font-family:%s;\">\r\n", fontStack)
	fmt.Fprintf(&b, "<table role=\"presentation\" cellpadding=\"0\" cellspacing=\"0\" border=\"0\" style=\"border-collapse:collapse;\"><tr>\r\n")
	fmt.Fprintf(&b, "<td align=\"center\" valign=\"middle\" width=\"28\" height=\"28\" style=\"width:28px;height:28px;line-height:0;\"><img src=\"cid:%s\" width=\"28\" height=\"28\" alt=\"DeskPeer\" style=\"display:block;width:28px;height:28px;border-radius:7px;border:0;\" /></td>\r\n", deskpeerLogoCID)
	fmt.Fprintf(&b, "<td style=\"padding-left:10px;font-family:%s;font-size:17px;font-weight:700;letter-spacing:-0.2px;color:#eef0ff;\">DeskPeer</td>\r\n", fontStack)
	fmt.Fprintf(&b, "</tr></table>\r\n</td>\r\n")
	fmt.Fprintf(&b, "<td align=\"right\" valign=\"middle\">\r\n")
	fmt.Fprintf(&b, "<span style=\"display:inline-block;padding:4px 12px;background-color:#1c2334;border:1px solid #48536d;border-radius:999px;font-family:%s;font-size:12px;font-weight:600;line-height:16px;color:#b4c5ff;\">%s</span>\r\n", fontStack, html.EscapeString(p.Badge))
	fmt.Fprintf(&b, "</td>\r\n</tr></table>\r\n")
	fmt.Fprintf(&b, "<h1 style=\"margin:20px 0 0 0;font-family:%s;font-size:22px;font-weight:700;line-height:1.35;letter-spacing:-0.3px;color:#ffffff;\">%s</h1>\r\n", fontStack, html.EscapeString(p.Title))
	fmt.Fprintf(&b, "<p style=\"margin:6px 0 0 0;font-family:%s;font-size:13px;line-height:1.5;color:#bcc7de;\">%s</p>\r\n", fontStack, html.EscapeString(p.Subtitle))
	fmt.Fprintf(&b, "</td></tr>\r\n")
	// 2. Clean white main body
	fmt.Fprintf(&b, "<tr><td bgcolor=\"#ffffff\" style=\"padding:28px 32px 24px 32px;background-color:#ffffff;font-family:%s;\">\r\n", fontStack)
	fmt.Fprintf(&b, "<p style=\"margin:0 0 22px 0;font-family:%s;font-size:15px;line-height:1.65;color:#131b2e;\">%s</p>\r\n", fontStack, html.EscapeString(p.Intro))
	// Prominent verification code plaque
	fmt.Fprintf(&b, "<table role=\"presentation\" width=\"100%%\" cellpadding=\"0\" cellspacing=\"0\" border=\"0\" bgcolor=\"#f2f3ff\" style=\"width:100%%;background-color:#f2f3ff;border:1px solid #c3c6d7;border-radius:10px;border-collapse:separate;\">\r\n")
	fmt.Fprintf(&b, "<tr><td align=\"center\" bgcolor=\"#f2f3ff\" style=\"padding:22px 16px;background-color:#f2f3ff;border-radius:10px;text-align:center;\">\r\n")
	fmt.Fprintf(&b, "<div style=\"font-family:%s;font-size:11px;font-weight:600;letter-spacing:1.2px;line-height:1.4;color:#434655;\">%s</div>\r\n", monoStack, html.EscapeString(p.CodeEyebrow))
	fmt.Fprintf(&b, "<div style=\"margin:12px 0 10px 0;font-family:%s;font-size:34px;font-weight:700;letter-spacing:8px;line-height:1.2;color:#131b2e;\">%s</div>\r\n", monoStack, html.EscapeString(p.Code))
	fmt.Fprintf(&b, "<div style=\"font-family:%s;font-size:12px;line-height:1.5;color:#434655;\">%s</div>\r\n", fontStack, html.EscapeString(p.ValidityNote))
	fmt.Fprintf(&b, "</td></tr>\r\n</table>\r\n")
	// Two-column metadata strip
	fmt.Fprintf(&b, "<table role=\"presentation\" width=\"100%%\" cellpadding=\"0\" cellspacing=\"0\" border=\"0\" style=\"width:100%%;margin-top:22px;border-top:1px solid #e2e7f0;border-bottom:1px solid #e2e7f0;border-collapse:collapse;\"><tr>\r\n")
	fmt.Fprintf(&b, "<td align=\"left\" valign=\"top\" width=\"50%%\" style=\"padding:14px 12px 14px 0;font-family:%s;\">\r\n", fontStack)
	fmt.Fprintf(&b, "<div style=\"font-size:12px;line-height:1.4;color:#586377;\">%s</div>\r\n", html.EscapeString(p.AccountLabel))
	fmt.Fprintf(&b, "<div style=\"margin-top:4px;font-family:%s;font-size:12px;font-weight:600;line-height:1.5;color:#131b2e;word-break:break-all;\">%s</div>\r\n", monoStack, html.EscapeString(p.AccountValue))
	fmt.Fprintf(&b, "</td>\r\n")
	fmt.Fprintf(&b, "<td align=\"left\" valign=\"top\" width=\"50%%\" style=\"padding:14px 0 14px 12px;font-family:%s;\">\r\n", fontStack)
	fmt.Fprintf(&b, "<div style=\"font-size:12px;line-height:1.4;color:#586377;\">%s</div>\r\n", html.EscapeString(p.TimeLabel))
	fmt.Fprintf(&b, "<div style=\"margin-top:4px;font-family:%s;font-size:12px;font-weight:600;line-height:1.5;color:#131b2e;\">%s</div>\r\n", monoStack, html.EscapeString(p.TimeValue))
	fmt.Fprintf(&b, "</td>\r\n</tr></table>\r\n")
	// Restrained security callout with left accent bar
	fmt.Fprintf(&b, "<table role=\"presentation\" width=\"100%%\" cellpadding=\"0\" cellspacing=\"0\" border=\"0\" style=\"width:100%%;margin-top:20px;border-collapse:collapse;\"><tr>\r\n")
	fmt.Fprintf(&b, "<td width=\"3\" bgcolor=\"#2563eb\" style=\"width:3px;background-color:#2563eb;font-size:0;line-height:0;\">&nbsp;</td>\r\n")
	fmt.Fprintf(&b, "<td style=\"padding:2px 0 2px 14px;font-family:%s;font-size:13px;line-height:1.65;color:#434655;\">%s</td>\r\n", fontStack, html.EscapeString(p.SecurityNote))
	fmt.Fprintf(&b, "</tr></table>\r\n")
	fmt.Fprintf(&b, "</td></tr>\r\n")
	// 3. Quiet minimal footer
	fmt.Fprintf(&b, "<tr><td align=\"left\" bgcolor=\"#f8f9fc\" style=\"padding:16px 32px;background-color:#f8f9fc;border-top:1px solid #e2e7f0;font-family:%s;font-size:12px;line-height:1.5;color:#586377;\">%s</td></tr>\r\n", fontStack, html.EscapeString(p.AutoReplyNote))
	fmt.Fprintf(&b, "</table>\r\n</td></tr>\r\n</table>\r\n</body>\r\n</html>\r\n")
	return b.String()
}

func writeQuotedPrintable(dst *bytes.Buffer, content string) error {
	w := quotedprintable.NewWriter(dst)
	if _, err := w.Write([]byte(content)); err != nil {
		return err
	}
	return w.Close()
}

func writeWrappedBase64(dst *bytes.Buffer, raw []byte) {
	encoded := base64.StdEncoding.EncodeToString(raw)
	const lineLen = 76
	for len(encoded) > lineLen {
		dst.WriteString(encoded[:lineLen])
		dst.WriteString("\r\n")
		encoded = encoded[lineLen:]
	}
	if len(encoded) > 0 {
		dst.WriteString(encoded)
		dst.WriteString("\r\n")
	}
}

// SendPasswordResetCode transmits a single-use password reset verification code email over TLS SMTP.
func (s *SMTPSender) SendPasswordResetCode(ctx context.Context, toEmail, code, locale string, ttl time.Duration) error {
	if s == nil {
		return errors.New("smtp sender is nil")
	}
	rawMsg, err := buildPasswordResetMessage(s.fromHeader, s.fromDomain, toEmail, code, locale, ttl, time.Now().UTC())
	if err != nil {
		return err
	}
	return s.sendRaw(ctx, strings.TrimSpace(toEmail), rawMsg)
}

// SendRegistrationCode transmits a single-use account registration verification code email over TLS SMTP.
func (s *SMTPSender) SendRegistrationCode(ctx context.Context, toEmail, code, locale string, ttl time.Duration) error {
	if s == nil {
		return errors.New("smtp sender is nil")
	}
	rawMsg, err := buildRegistrationMessage(s.fromHeader, s.fromDomain, toEmail, code, locale, ttl, time.Now().UTC())
	if err != nil {
		return err
	}
	return s.sendRaw(ctx, strings.TrimSpace(toEmail), rawMsg)
}

func (s *SMTPSender) sendRaw(ctx context.Context, toAddr string, rawMsg []byte) error {
	deadline := time.Now().Add(s.cfg.Timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	sendCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	tlsCfg := &tls.Config{
		ServerName:         s.cfg.Host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: s.cfg.InsecureSkipVerify,
	}

	dialer := &net.Dialer{Timeout: s.cfg.Timeout}
	var conn net.Conn
	var err error
	implicitTLS := s.cfg.Port == 465
	if implicitTLS {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(sendCtx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(sendCtx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("dial smtp %s: %w", addr, err)
	}
	_ = conn.SetDeadline(deadline)

	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp client init: %w", err)
	}
	defer func() { _ = c.Close() }()

	if err := c.Hello(s.fromDomain); err != nil {
		return fmt.Errorf("smtp ehlo: %w", err)
	}
	if !implicitTLS {
		ok, _ := c.Extension("STARTTLS")
		if !ok {
			return errors.New("smtp server does not advertise STARTTLS")
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if s.cfg.Username != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(s.fromAddr); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	if err := c.Rcpt(toAddr); err != nil {
		return fmt.Errorf("smtp rcpt to: %w", err)
	}
	wc, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := wc.Write(rawMsg); err != nil {
		_ = wc.Close()
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("smtp finish body: %w", err)
	}
	return c.Quit()
}
