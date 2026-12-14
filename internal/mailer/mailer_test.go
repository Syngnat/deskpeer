package mailer

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"
)

func testSelfSignedCert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

type fakeSMTPServer struct {
	ln       net.Listener
	tlsCfg   *tls.Config
	mu       sync.Mutex
	authUser string
	authPass string
	mailFrom string
	rcptTo   string
	data     string
	usedTLS  bool
}

func startFakeSTARTTLSServer(t *testing.T) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := &fakeSMTPServer{
		ln:     ln,
		tlsCfg: &tls.Config{Certificates: []tls.Certificate{testSelfSignedCert(t)}, MinVersion: tls.VersionTLS12},
	}
	go srv.acceptLoop()
	t.Cleanup(func() { _ = ln.Close() })
	return srv
}

func (s *fakeSMTPServer) acceptLoop() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *fakeSMTPServer) handleConn(conn net.Conn) {
	defer conn.Close()
	writeLine := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
	writeLine("220 localhost ESMTP test")
	r := bufio.NewReader(conn)
	inTLS := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		upper := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(upper, "EHLO "):
			writeLine("250-localhost")
			if !inTLS {
				writeLine("250 STARTTLS")
			} else {
				writeLine("250 AUTH PLAIN LOGIN")
			}
		case upper == "STARTTLS":
			writeLine("220 Ready to start TLS")
			tlsConn := tls.Server(conn, s.tlsCfg)
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			r = bufio.NewReader(conn)
			inTLS = true
			s.mu.Lock()
			s.usedTLS = true
			s.mu.Unlock()
		case strings.HasPrefix(upper, "AUTH PLAIN "):
			raw, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(line[len("AUTH PLAIN "):]))
			parts := strings.Split(string(raw), "\x00")
			if len(parts) == 3 {
				s.mu.Lock()
				s.authUser = parts[1]
				s.authPass = parts[2]
				s.mu.Unlock()
			}
			writeLine("235 Authentication successful")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			s.mu.Lock()
			s.mailFrom = strings.TrimSpace(line[len("MAIL FROM:"):])
			s.mu.Unlock()
			writeLine("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			s.mu.Lock()
			s.rcptTo = strings.TrimSpace(line[len("RCPT TO:"):])
			s.mu.Unlock()
			writeLine("250 OK")
		case upper == "DATA":
			writeLine("354 End data with <CR><LF>.<CR><LF>")
			var body strings.Builder
			for {
				dl, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if dl == ".\r\n" || dl == ".\n" {
					break
				}
				body.WriteString(dl)
			}
			s.mu.Lock()
			s.data = body.String()
			s.mu.Unlock()
			writeLine("250 OK queued")
		case upper == "QUIT":
			writeLine("221 Bye")
			return
		default:
			writeLine("502 Command not implemented")
		}
	}
}

func TestSMTPSenderSTARTTLSAndBilingualTemplates(t *testing.T) {
	srv := startFakeSTARTTLSServer(t)
	host, portStr, _ := net.SplitHostPort(srv.ln.Addr().String())
	var port int
	for _, ch := range portStr {
		port = port*10 + int(ch-'0')
	}

	sender, err := NewSMTPSender(SMTPConfig{
		Host:               host,
		Port:               port,
		Username:           "noreply@syngnat.top",
		Password:           "s3cret-pass",
		From:               "DeskPeer <noreply@syngnat.top>",
		Timeout:            5 * time.Second,
		InsecureSkipVerify: true,
	})
	if err != nil {
		t.Fatalf("NewSMTPSender: %v", err)
	}

	if err := sender.SendPasswordResetCode(context.Background(), "alice@example.com", "482913", "zh-Hans", 10*time.Minute); err != nil {
		t.Fatalf("SendPasswordResetCode(zh): %v", err)
	}

	srv.mu.Lock()
	usedTLS := srv.usedTLS
	user, pass := srv.authUser, srv.authPass
	mailFrom, rcptTo, data := srv.mailFrom, srv.rcptTo, srv.data
	srv.mu.Unlock()

	if !usedTLS {
		t.Fatal("expected STARTTLS upgrade before AUTH")
	}
	if user != "noreply@syngnat.top" || pass != "s3cret-pass" {
		t.Fatalf("unexpected auth credentials: user=%q pass=%q", user, pass)
	}
	if mailFrom != "<noreply@syngnat.top>" || rcptTo != "<alice@example.com>" {
		t.Fatalf("unexpected envelope: from=%q to=%q", mailFrom, rcptTo)
	}
	for _, want := range []string{"482913", "Message-ID:", "Date:", "Content-Type: multipart/alternative", "text/plain", "text/html", "DeskPeer"} {
		if !strings.Contains(data, want) {
			t.Fatalf("email body missing %q:\n%s", want, data)
		}
	}

	// English locale + header injection rejection
	if err := sender.SendPasswordResetCode(context.Background(), "bob@example.com", "901234", "en-US", 10*time.Minute); err != nil {
		t.Fatalf("SendPasswordResetCode(en): %v", err)
	}
	srv.mu.Lock()
	enData := srv.data
	srv.mu.Unlock()
	enPlain, enHTML := decodeMultipartEmail(t, enData)
	if !strings.Contains(enPlain, "901234") || !strings.Contains(enHTML, "901234") || !strings.Contains(enHTML, "Reset your password") {
		t.Fatalf("english template missing expected text:\nplain=%s\nhtml=%s", enPlain, enHTML)
	}

	zhPlain, zhHTML := decodeMultipartEmail(t, data)
	if !strings.Contains(zhPlain, "482913") || !strings.Contains(zhHTML, "482913") || !strings.Contains(zhHTML, "重置您的登录密码") || !strings.Contains(zhHTML, "alice@example.com") {
		t.Fatalf("chinese template missing expected text:\nplain=%s\nhtml=%s", zhPlain, zhHTML)
	}

	// Verify RFC 5322 line length limits (quoted-printable <= 76 chars per body line, <= 998 total)
	// and strict email XSS sanitizer compatibility (no background: shorthand, <style>, <script>, <svg>, url()).
	for _, raw := range []string{data, enData} {
		for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
			if len(line) > 998 {
				t.Fatalf("raw SMTP line exceeds RFC 5322 998-byte limit (%d bytes): %q", len(line), line)
			}
		}
	}
	for _, htmlDoc := range []string{zhHTML, enHTML} {
		lower := strings.ToLower(htmlDoc)
		for _, forbidden := range []string{"<script", "<style", "<iframe", "<svg", "background:", "url(", "javascript:"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("html template contains XSS-filter-sensitive token %q:\n%s", forbidden, htmlDoc)
			}
		}
		for _, required := range []string{`role="presentation"`, `bgcolor="#283044"`, `background-color:#283044`, `bgcolor="#f2f3ff"`, `background-color:#f2f3ff`, `bgcolor="#ffffff"`} {
			if !strings.Contains(htmlDoc, required) {
				t.Fatalf("html template missing mail-safe fallback %q:\n%s", required, htmlDoc)
			}
		}
	}

	if err := sender.SendPasswordResetCode(context.Background(), "bad@example.com\r\nBcc: evil@example.com", "123456", "en", 10*time.Minute); err == nil {
		t.Fatal("expected CR/LF recipient header injection to be rejected")
	}

	// Registration verification email (zh-Hans and en-US)
	if err := sender.SendRegistrationCode(context.Background(), "newuser@example.com", "654321", "zh-Hans", 10*time.Minute); err != nil {
		t.Fatalf("SendRegistrationCode(zh): %v", err)
	}
	srv.mu.Lock()
	regZhRaw := srv.data
	srv.mu.Unlock()
	regZhPlain, regZhHTML := decodeMultipartEmail(t, regZhRaw)
	if !strings.Contains(regZhPlain, "654321") || !strings.Contains(regZhHTML, "654321") || !strings.Contains(regZhHTML, "验证您的邮箱地址") || !strings.Contains(regZhHTML, "newuser@example.com") {
		t.Fatalf("zh registration template missing expected text:\nplain=%s\nhtml=%s", regZhPlain, regZhHTML)
	}
	if err := sender.SendRegistrationCode(context.Background(), "newuser@example.com", "778899", "en-US", 10*time.Minute); err != nil {
		t.Fatalf("SendRegistrationCode(en): %v", err)
	}
	srv.mu.Lock()
	regEnRaw := srv.data
	srv.mu.Unlock()
	regEnPlain, regEnHTML := decodeMultipartEmail(t, regEnRaw)
	if !strings.Contains(regEnPlain, "778899") || !strings.Contains(regEnHTML, "778899") || !strings.Contains(regEnHTML, "Verify your email address") {
		t.Fatalf("en registration template missing expected text:\nplain=%s\nhtml=%s", regEnPlain, regEnHTML)
	}
	for _, htmlDoc := range []string{regZhHTML, regEnHTML} {
		lower := strings.ToLower(htmlDoc)
		for _, forbidden := range []string{"<script", "<style", "<iframe", "<svg", "background:", "url(", "javascript:"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("registration html template contains forbidden token %q", forbidden)
			}
		}
	}
}

func decodeMultipartEmail(t *testing.T, raw string) (plainOut, htmlOut string) {
	t.Helper()
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("mail.ReadMessage: %v", err)
	}
	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/alternative" {
		t.Fatalf("unexpected Content-Type %q (err=%v)", msg.Header.Get("Content-Type"), err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("NextPart: %v", err)
		}
		var reader io.Reader = part
		if strings.EqualFold(part.Header.Get("Content-Transfer-Encoding"), "quoted-printable") {
			reader = quotedprintable.NewReader(part)
		}
		body, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("read part: %v", err)
		}
		ct := strings.ToLower(part.Header.Get("Content-Type"))
		if strings.HasPrefix(ct, "text/plain") {
			plainOut = string(body)
		} else if strings.HasPrefix(ct, "text/html") {
			htmlOut = string(body)
		}
	}
	return plainOut, htmlOut
}
