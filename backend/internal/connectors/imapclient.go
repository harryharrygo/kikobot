package connectors

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type MailConfig struct {
	Email    string
	Username string
	Password string
	IMAPHost string
	IMAPPort int
	SMTPHost string
	SMTPPort int
}

type MailSummary struct {
	ID      string `json:"id"`
	Subject string `json:"subject"`
	From    string `json:"from"`
	To      string `json:"to,omitempty"`
	Date    string `json:"date"`
	Unread  bool   `json:"unread"`
	Snippet string `json:"snippet,omitempty"`
}

type MailDetail struct {
	ID          string   `json:"id"`
	Subject     string   `json:"subject"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	Cc          string   `json:"cc,omitempty"`
	Date        string   `json:"date"`
	Body        string   `json:"body"`
	Attachments []string `json:"attachments,omitempty"`
}

// ---------- Minimal Stdlib TLS IMAP4rev1 Client ----------

type imapConn struct {
	conn net.Conn
	r    *bufio.Reader
	w    *bufio.Writer
	seq  int
}

func dialIMAP(ctx context.Context, cfg MailConfig) (*imapConn, error) {
	port := cfg.IMAPPort
	if port <= 0 {
		port = 993
	}
	addr := net.JoinHostPort(cfg.IMAPHost, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("连接 IMAP %s 失败: %w", addr, err)
	}
	tlsConn := tls.Client(rawConn, &tls.Config{ServerName: cfg.IMAPHost, MinVersion: tls.VersionTLS12})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("IMAP TLS 握手失败: %w", err)
	}
	_ = tlsConn.SetDeadline(time.Now().Add(25 * time.Second))

	ic := &imapConn{
		conn: tlsConn,
		r:    bufio.NewReaderSize(tlsConn, 64*1024),
		w:    bufio.NewWriter(tlsConn),
	}
	// Read server greeting
	greeting, err := ic.readLine()
	if err != nil {
		_ = ic.Close()
		return nil, fmt.Errorf("读取 IMAP 欢迎语失败: %w", err)
	}
	if !strings.HasPrefix(greeting, "* OK") && !strings.HasPrefix(greeting, "* PREAUTH") {
		_ = ic.Close()
		return nil, fmt.Errorf("IMAP 拒绝连接: %s", greeting)
	}

	user := cfg.Username
	if user == "" {
		user = cfg.Email
	}
	if _, err := ic.cmd(fmt.Sprintf("LOGIN %s %s", imapQuote(user), imapQuote(cfg.Password))); err != nil {
		_ = ic.Close()
		return nil, fmt.Errorf("IMAP 登录失败（请检查邮箱和授权码/应用专用密码）: %w", err)
	}
	return ic, nil
}

func (ic *imapConn) Close() error {
	_, _ = ic.w.WriteString("Z999 LOGOUT\r\n")
	_ = ic.w.Flush()
	return ic.conn.Close()
}

func (ic *imapConn) readLine() (string, error) {
	line, err := ic.r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

var literalTailRe = regexp.MustCompile(`\{(\d+)\}$`)

func (ic *imapConn) cmd(command string) ([]string, error) {
	ic.seq++
	tag := fmt.Sprintf("A%04d", ic.seq)
	if _, err := ic.w.WriteString(tag + " " + command + "\r\n"); err != nil {
		return nil, err
	}
	if err := ic.w.Flush(); err != nil {
		return nil, err
	}
	lines := []string{}
	for {
		line, err := ic.readLine()
		if err != nil {
			return nil, err
		}
		// Handle IMAP literal blocks {N}\r\n<N bytes>...
		for {
			m := literalTailRe.FindStringSubmatch(line)
			if len(m) != 2 {
				break
			}
			n, convErr := strconv.Atoi(m[1])
			if convErr != nil || n < 0 || n > 10<<20 {
				break
			}
			buf := make([]byte, n)
			if _, readErr := io.ReadFull(ic.r, buf); readErr != nil {
				return nil, readErr
			}
			rest, restErr := ic.readLine()
			if restErr != nil {
				return nil, restErr
			}
			line = line[:len(line)-len(m[0])] + "\n" + string(buf) + rest
		}
		if strings.HasPrefix(line, tag+" ") {
			rest := strings.TrimPrefix(line, tag+" ")
			if strings.HasPrefix(rest, "OK") {
				return lines, nil
			}
			return lines, errors.New(rest)
		}
		lines = append(lines, line)
	}
}

func imapQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func IMAPTest(ctx context.Context, cfg MailConfig) error {
	ic, err := dialIMAP(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = ic.Close() }()
	_, err = ic.cmd(`SELECT "INBOX"`)
	return err
}

func IMAPListFolders(ctx context.Context, cfg MailConfig) ([]string, error) {
	ic, err := dialIMAP(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ic.Close() }()
	lines, err := ic.cmd(`LIST "" "*"`)
	if err != nil {
		return nil, err
	}
	folders := []string{}
	for _, line := range lines {
		if !strings.HasPrefix(line, "* LIST ") {
			continue
		}
		parts := strings.Split(line, " ")
		if len(parts) > 0 {
			last := strings.Trim(parts[len(parts)-1], `"`)
			if idx := strings.LastIndex(line, `" "`); idx > 0 {
				last = strings.Trim(line[idx+3:], `"`)
			}
			if last != "" {
				folders = append(folders, last)
			}
		}
	}
	return folders, nil
}

func IMAPListMessages(ctx context.Context, cfg MailConfig, folder, query string, unreadOnly bool, limit int) ([]MailSummary, error) {
	if folder == "" {
		folder = "INBOX"
	}
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	ic, err := dialIMAP(ctx, cfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = ic.Close() }()
	if _, err := ic.cmd("SELECT " + imapQuote(folder)); err != nil {
		return nil, fmt.Errorf("打开文件夹 %s 失败: %w", folder, err)
	}

	searchCriteria := "ALL"
	var parts []string
	if unreadOnly {
		parts = append(parts, "UNSEEN")
	}
	q := strings.TrimSpace(query)
	if q != "" {
		parts = append(parts, "TEXT "+imapQuote(q))
	}
	if len(parts) > 0 {
		searchCriteria = strings.Join(parts, " ")
	}

	lines, err := ic.cmd("UID SEARCH " + searchCriteria)
	if err != nil {
		// Fallback to ALL if server rejects non-ASCII TEXT search.
		lines, err = ic.cmd("UID SEARCH ALL")
		if err != nil {
			return nil, err
		}
	}

	var uids []string
	for _, line := range lines {
		if strings.HasPrefix(line, "* SEARCH") {
			fields := strings.Fields(strings.TrimPrefix(line, "* SEARCH"))
			uids = append(uids, fields...)
		}
	}
	if len(uids) == 0 {
		return []MailSummary{}, nil
	}
	// Take newest N UIDs in reverse chronological order.
	if len(uids) > limit {
		uids = uids[len(uids)-limit:]
	}
	uidSet := strings.Join(uids, ",")
	fetchLines, err := ic.cmd("UID FETCH " + uidSet + " (UID FLAGS BODY.PEEK[HEADER.FIELDS (FROM TO SUBJECT DATE)])")
	if err != nil {
		return nil, err
	}

	uidRe := regexp.MustCompile(`UID (\d+)`)
	out := make([]MailSummary, 0, len(uids))
	for _, raw := range fetchLines {
		if !strings.HasPrefix(raw, "* ") {
			continue
		}
		m := uidRe.FindStringSubmatch(raw)
		if len(m) != 2 {
			continue
		}
		uid := m[1]
		unread := !strings.Contains(raw, `\Seen`)
		headerPart := ""
		if nl := strings.IndexByte(raw, '\n'); nl >= 0 {
			headerPart = raw[nl+1:]
		}
		msg, parseErr := mail.ReadMessage(strings.NewReader(headerPart + "\r\n\r\n"))
		sum := MailSummary{ID: uid, Unread: unread}
		if parseErr == nil {
			sum.Subject = decodeMIMEHeader(msg.Header.Get("Subject"))
			sum.From = decodeMIMEHeader(msg.Header.Get("From"))
			sum.To = decodeMIMEHeader(msg.Header.Get("To"))
			sum.Date = msg.Header.Get("Date")
		}
		out = append(out, sum)
	}
	// Reverse so newest email is first.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func IMAPGetMessage(ctx context.Context, cfg MailConfig, folder, uid string) (MailDetail, error) {
	if folder == "" {
		folder = "INBOX"
	}
	if _, err := strconv.Atoi(strings.TrimSpace(uid)); err != nil {
		return MailDetail{}, fmt.Errorf("无效的邮件 UID: %s", uid)
	}
	ic, err := dialIMAP(ctx, cfg)
	if err != nil {
		return MailDetail{}, err
	}
	defer func() { _ = ic.Close() }()
	if _, err := ic.cmd("SELECT " + imapQuote(folder)); err != nil {
		return MailDetail{}, err
	}
	lines, err := ic.cmd("UID FETCH " + strings.TrimSpace(uid) + " (BODY.PEEK[])")
	if err != nil {
		return MailDetail{}, err
	}
	for _, raw := range lines {
		if nl := strings.IndexByte(raw, '\n'); nl >= 0 {
			bodyRaw := strings.TrimSuffix(raw[nl+1:], ")")
			return parseRFC822Message(uid, bodyRaw)
		}
	}
	return MailDetail{}, fmt.Errorf("未找到 UID=%s 的邮件", uid)
}

func IMAPMarkRead(ctx context.Context, cfg MailConfig, folder, uid string, read bool) error {
	if folder == "" {
		folder = "INBOX"
	}
	if _, err := strconv.Atoi(strings.TrimSpace(uid)); err != nil {
		return fmt.Errorf("无效的邮件 UID: %s", uid)
	}
	ic, err := dialIMAP(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = ic.Close() }()
	if _, err := ic.cmd("SELECT " + imapQuote(folder)); err != nil {
		return err
	}
	op := "+FLAGS.SILENT"
	if !read {
		op = "-FLAGS.SILENT"
	}
	_, err = ic.cmd(fmt.Sprintf("UID STORE %s %s (\\Seen)", strings.TrimSpace(uid), op))
	return err
}

func SMTPSendMessage(ctx context.Context, cfg MailConfig, to, cc, subject, body string) error {
	port := cfg.SMTPPort
	if port <= 0 {
		port = 465
	}
	user := cfg.Username
	if user == "" {
		user = cfg.Email
	}
	addr := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(port))

	toList := splitAddresses(to)
	ccList := splitAddresses(cc)
	if len(toList) == 0 {
		return errors.New("收件人 to 不能为空")
	}
	allRcpts := append(append([]string(nil), toList...), ccList...)

	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\n", cfg.Email)
	fmt.Fprintf(&msg, "To: %s\r\n", strings.Join(toList, ", "))
	if len(ccList) > 0 {
		fmt.Fprintf(&msg, "Cc: %s\r\n", strings.Join(ccList, ", "))
	}
	fmt.Fprintf(&msg, "Subject: %s\r\n", mime.BEncoding.Encode("utf-8", subject))
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	msg.WriteString("Content-Transfer-Encoding: base64\r\n\r\n")
	msg.WriteString(base64.StdEncoding.EncodeToString([]byte(body)))

	auth := smtp.PlainAuth("", user, cfg.Password, cfg.SMTPHost)
	tlsCfg := &tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: 15 * time.Second}

	var client *smtp.Client
	if port == 465 {
		rawConn, err := dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return fmt.Errorf("连接 SMTP %s 失败: %w", addr, err)
		}
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return fmt.Errorf("SMTP TLS 握手失败: %w", err)
		}
		client, err = smtp.NewClient(tlsConn, cfg.SMTPHost)
		if err != nil {
			_ = tlsConn.Close()
			return err
		}
	} else {
		rawConn, err := dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return fmt.Errorf("连接 SMTP %s 失败: %w", addr, err)
		}
		client, err = smtp.NewClient(rawConn, cfg.SMTPHost)
		if err != nil {
			_ = rawConn.Close()
			return err
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			_ = client.Close()
			return fmt.Errorf("SMTP STARTTLS 失败: %w", err)
		}
	}
	defer func() { _ = client.Close() }()

	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("SMTP 认证失败: %w", err)
	}
	if err := client.Mail(cfg.Email); err != nil {
		return err
	}
	for _, rcpt := range allRcpts {
		if err := client.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg.Bytes()); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

// ---------- MIME & RFC822 Parsing Helpers ----------

func decodeMIMEHeader(raw string) string {
	dec := new(mime.WordDecoder)
	out, err := dec.DecodeHeader(raw)
	if err != nil {
		return raw
	}
	return out
}

func parseRFC822Message(id, raw string) (MailDetail, error) {
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		return MailDetail{ID: id, Body: clampBody(raw)}, nil
	}
	detail := MailDetail{
		ID:      id,
		Subject: decodeMIMEHeader(msg.Header.Get("Subject")),
		From:    decodeMIMEHeader(msg.Header.Get("From")),
		To:      decodeMIMEHeader(msg.Header.Get("To")),
		Cc:      decodeMIMEHeader(msg.Header.Get("Cc")),
		Date:    msg.Header.Get("Date"),
	}
	plain, htmlText, atts := extractPart(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Body)
	if strings.TrimSpace(plain) != "" {
		detail.Body = clampBody(plain)
	} else {
		detail.Body = clampBody(stripHTMLTags(htmlText))
	}
	detail.Attachments = atts
	return detail, nil
}

func extractPart(contentType, transferEnc string, body io.Reader) (plain, htmlText string, atts []string) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		raw, _ := io.ReadAll(io.LimitReader(body, 256*1024))
		return decodeTransfer(transferEnc, raw), "", nil
	}
	if strings.HasPrefix(mediaType, "multipart/") && params["boundary"] != "" {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			part, nextErr := mr.NextPart()
			if nextErr != nil {
				break
			}
			if fn := decodeMIMEHeader(part.FileName()); fn != "" {
				atts = append(atts, fn)
				continue
			}
			p, h, a := extractPart(part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part)
			if plain == "" && p != "" {
				plain = p
			}
			if htmlText == "" && h != "" {
				htmlText = h
			}
			atts = append(atts, a...)
		}
		return plain, htmlText, atts
	}
	raw, _ := io.ReadAll(io.LimitReader(body, 256*1024))
	decoded := decodeTransfer(transferEnc, raw)
	if mediaType == "text/html" {
		return "", decoded, nil
	}
	if strings.HasPrefix(mediaType, "text/") || mediaType == "" {
		return decoded, "", nil
	}
	return "", "", nil
}

func decodeTransfer(enc string, raw []byte) string {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		cleaned := bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r"), nil), []byte("\n"), nil)
		if dec, err := base64.StdEncoding.DecodeString(string(cleaned)); err == nil {
			return string(dec)
		}
	case "quoted-printable":
		if dec, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(raw))); err == nil {
			return string(dec)
		}
	}
	return string(raw)
}

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

func stripHTMLTags(s string) string {
	return strings.TrimSpace(htmlTagRe.ReplaceAllString(s, " "))
}

func clampBody(s string) string {
	const limit = 16000
	s = strings.TrimSpace(s)
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "\n... [正文过长已截断]"
}

func splitAddresses(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' })
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
