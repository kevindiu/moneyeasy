package ingest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

const (
	imapDialTimeout     = 15 * time.Second
	imapSessionDeadline = 60 * time.Second
	imapMaxBatchPerSync = 30
)

// IMAPPoller periodically polls one or more IMAP mailboxes for incoming expense emails.
type IMAPPoller struct {
	store    *db.Store
	pipeline *Pipeline
	mu       sync.Mutex
}

func NewIMAPPoller(store *db.Store, pipeline *Pipeline) *IMAPPoller {
	return &IMAPPoller{
		store:    store,
		pipeline: pipeline,
	}
}

// Start runs a dynamic background polling loop until ctx is canceled.
func (p *IMAPPoller) Start(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Minute)
	defer ticker.Stop()

	var lastAttempt time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			var cfg domain.EmailSettings
			if err := p.store.GetSetting(ctx, "email", &cfg); err != nil {
				continue
			}
			cfg.NormalizeAccounts()
			hasActive := false
			for _, acc := range cfg.Accounts {
				eff := applyAccountEnvFallback(acc)
				if eff.Enabled && eff.Host != "" && eff.Username != "" && eff.Password != "" {
					hasActive = true
					break
				}
			}
			if !hasActive {
				continue
			}
			interval := time.Duration(maxInt(cfg.PollIntervalMinutes, 1)) * time.Minute
			if !lastAttempt.IsZero() && time.Since(lastAttempt) < interval {
				continue
			}
			lastAttempt = time.Now()
			if count, err := p.SyncNow(ctx); err != nil {
				log.Printf("imap: poll error: %v", err)
			} else if count > 0 {
				log.Printf("imap: processed %d new email(s)", count)
			}
		}
	}
}

// TestConnection verifies IMAP TLS dial, login, and folder selection for a legacy EmailSettings payload.
func (p *IMAPPoller) TestConnection(ctx context.Context, cfg domain.EmailSettings) error {
	cfg.NormalizeAccounts()
	if len(cfg.Accounts) > 0 {
		return p.TestAccountConnection(ctx, cfg.Accounts[0])
	}
	return fmt.Errorf("IMAP host, username, and password are required")
}

// TestAccountConnection verifies IMAP TLS dial, login, and folder selection for a single IMAPAccount.
func (p *IMAPPoller) TestAccountConnection(ctx context.Context, acc domain.IMAPAccount) error {
	eff := applyAccountEnvFallback(acc)
	if eff.Host == "" || eff.Username == "" || eff.Password == "" {
		return fmt.Errorf("IMAP host, username, and password are required")
	}
	port := eff.Port
	if port <= 0 {
		port = 993
	}
	folder := strings.TrimSpace(eff.Folder)
	if folder == "" {
		folder = "INBOX"
	}

	client, err := dialIMAPTLS(ctx, eff.Host, port)
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.Login(eff.Username, eff.Password).Wait(); err != nil {
		return fmt.Errorf("imap login: %w", err)
	}
	if _, err := client.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return fmt.Errorf("select %s: %w", folder, err)
	}
	_ = client.Logout().Wait()
	return nil
}

// SyncNow fetches new emails across all enabled IMAP accounts.
func (p *IMAPPoller) SyncNow(ctx context.Context) (int, error) {
	return p.syncAccounts(ctx, "")
}

// SyncAccount fetches new emails for a single specified IMAP account ID (even if background polling is disabled on it).
func (p *IMAPPoller) SyncAccount(ctx context.Context, accountID string) (int, error) {
	return p.syncAccounts(ctx, strings.TrimSpace(accountID))
}

func (p *IMAPPoller) syncAccounts(ctx context.Context, targetAccountID string) (int, error) {
	if !p.mu.TryLock() {
		return 0, fmt.Errorf("IMAP sync already in progress")
	}
	defer p.mu.Unlock()

	var cfg domain.EmailSettings
	if err := p.store.GetSetting(ctx, "email", &cfg); err != nil {
		return 0, err
	}
	cfg.NormalizeAccounts()
	if len(cfg.Accounts) == 0 {
		return 0, fmt.Errorf("no IMAP accounts configured")
	}

	totalProcessed := 0
	attempted := 0
	var errs []string

	for i := range cfg.Accounts {
		acc := cfg.Accounts[i]
		if targetAccountID != "" {
			if acc.ID != targetAccountID {
				continue
			}
		} else if !acc.Enabled {
			continue
		}

		attempted++
		n, updatedAcc, err := p.syncOneAccount(ctx, acc)
		cfg.Accounts[i] = updatedAcc
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", updatedAcc.Name, err))
		} else {
			totalProcessed += n
		}
	}

	if attempted == 0 {
		if targetAccountID != "" {
			return 0, fmt.Errorf("IMAP account %q not found", targetAccountID)
		}
		return 0, fmt.Errorf("no enabled IMAP accounts")
	}

	// Mirror first account status to legacy top-level fields for backward compatibility
	if len(cfg.Accounts) > 0 {
		cfg.LastUID = cfg.Accounts[0].LastUID
		cfg.LastSyncAt = cfg.Accounts[0].LastSyncAt
		cfg.LastError = cfg.Accounts[0].LastError
	}
	_ = p.store.SaveSetting(ctx, "email", cfg)

	if len(errs) > 0 && len(errs) == attempted {
		return totalProcessed, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return totalProcessed, nil
}

func (p *IMAPPoller) syncOneAccount(ctx context.Context, acc domain.IMAPAccount) (int, domain.IMAPAccount, error) {
	now := time.Now().UTC()
	eff := applyAccountEnvFallback(acc)
	if eff.Host == "" || eff.Username == "" || eff.Password == "" {
		err := fmt.Errorf("IMAP credentials not configured")
		acc.LastSyncAt = &now
		acc.LastError = err.Error()
		return 0, acc, err
	}
	port := eff.Port
	if port <= 0 {
		port = 993
	}
	folder := strings.TrimSpace(eff.Folder)
	if folder == "" {
		folder = "INBOX"
	}

	client, err := dialIMAPTLS(ctx, eff.Host, port)
	if err != nil {
		acc.LastSyncAt = &now
		acc.LastError = err.Error()
		return 0, acc, err
	}
	defer client.Close()

	if err := client.Login(eff.Username, eff.Password).Wait(); err != nil {
		err = fmt.Errorf("login: %w", err)
		acc.LastSyncAt = &now
		acc.LastError = err.Error()
		return 0, acc, err
	}
	selData, err := client.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		err = fmt.Errorf("select %s: %w", folder, err)
		acc.LastSyncAt = &now
		acc.LastError = err.Error()
		return 0, acc, err
	}

	// Reset LastUID automatically if mailbox UIDValidity changed (e.g. folder switched or recreated)
	lastUID := acc.LastUID
	if selData != nil && selData.UIDValidity != 0 {
		if acc.UIDValidity != 0 && acc.UIDValidity != selData.UIDValidity {
			lastUID = 0
		}
		acc.UIDValidity = selData.UIDValidity
	}

	var criteria imap.SearchCriteria
	if lastUID > 0 {
		var uidSet imap.UIDSet
		uidSet.AddRange(imap.UID(lastUID+1), 0)
		criteria.UID = []imap.UIDSet{uidSet}
	} else {
		criteria.Since = time.Now().AddDate(0, 0, -7)
	}

	searchData, err := client.UIDSearch(&criteria, nil).Wait()
	if err != nil {
		err = fmt.Errorf("uid search: %w", err)
		acc.LastSyncAt = &now
		acc.LastError = err.Error()
		return 0, acc, err
	}

	uids := searchData.AllUIDs()
	filtered := make([]imap.UID, 0, len(uids))
	for _, u := range uids {
		if uint32(u) > lastUID {
			filtered = append(filtered, u)
		}
	}
	if len(filtered) == 0 {
		acc.LastUID = lastUID
		acc.LastSyncAt = &now
		acc.LastError = ""
		_ = client.Logout().Wait()
		return 0, acc, nil
	}
	if len(filtered) > imapMaxBatchPerSync {
		filtered = filtered[len(filtered)-imapMaxBatchPerSync:]
	}

	var fetchSet imap.UIDSet
	fetchSet.AddNum(filtered...)
	bodySection := &imap.FetchItemBodySection{Peek: true}
	fetchOpts := &imap.FetchOptions{
		UID:          true,
		InternalDate: true,
		BodySection:  []*imap.FetchItemBodySection{bodySection},
	}

	msgs, err := client.Fetch(fetchSet, fetchOpts).Collect()
	if err != nil {
		err = fmt.Errorf("fetch: %w", err)
		acc.LastSyncAt = &now
		acc.LastError = err.Error()
		return 0, acc, err
	}
	_ = client.Logout().Wait()

	maxUID := lastUID
	processed := 0
	for _, msg := range msgs {
		if uint32(msg.UID) > maxUID {
			maxUID = uint32(msg.UID)
		}
		rawBytes := msg.FindBodySection(bodySection)
		if len(rawBytes) == 0 {
			continue
		}
		emailIn := parseRawMIMEMessage(rawBytes, msg.InternalDate)
		emailIn.SenderWhitelist = acc.SenderWhitelist
		emailIn.SubjectKeywords = acc.SubjectKeywords
		if _, err := p.pipeline.ProcessEmail(ctx, emailIn); err != nil {
			log.Printf("imap[%s]: process uid %d error: %v", acc.Name, msg.UID, err)
			continue
		}
		processed++
	}

	acc.LastUID = maxUID
	acc.LastSyncAt = &now
	acc.LastError = ""
	return processed, acc, nil
}

func dialIMAPTLS(ctx context.Context, host string, port int) (*imapclient.Client, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: imapDialTimeout}
	rawConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	_ = rawConn.SetDeadline(time.Now().Add(imapSessionDeadline))
	tlsConn := tls.Client(rawConn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("tls handshake %s: %w", addr, err)
	}
	return imapclient.New(tlsConn, nil), nil
}

func applyAccountEnvFallback(acc domain.IMAPAccount) domain.IMAPAccount {
	if acc.Password == "" {
		if v := os.Getenv("IMAP_PASSWORD"); v != "" {
			acc.Password = v
		}
	}
	return acc
}

func parseRawMIMEMessage(raw []byte, fallbackDate time.Time) EmailInput {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return EmailInput{
			Body:       string(raw),
			ReceivedAt: fallbackDate.UTC().Format(time.RFC3339),
			RawPayload: string(raw),
		}
	}

	dec := &mime.WordDecoder{CharsetReader: charsetReader}
	decodeHeader := func(v string) string {
		if v == "" {
			return ""
		}
		out, err := dec.DecodeHeader(v)
		if err != nil {
			return v
		}
		return out
	}

	from := decodeHeader(msg.Header.Get("From"))
	subject := decodeHeader(msg.Header.Get("Subject"))
	messageID := strings.TrimSpace(msg.Header.Get("Message-ID"))
	receivedAt := fallbackDate
	if d, err := msg.Header.Date(); err == nil && !d.IsZero() {
		receivedAt = d
	}

	plainBody, htmlBody := extractEmailBodies(
		msg.Header.Get("Content-Type"),
		msg.Header.Get("Content-Transfer-Encoding"),
		msg.Header.Get("Content-Disposition"),
		msg.Body,
	)
	body := plainBody
	if strings.TrimSpace(body) == "" && strings.TrimSpace(htmlBody) != "" {
		body = stripHTMLTags(htmlBody)
	}

	return EmailInput{
		From:       from,
		Subject:    subject,
		Body:       body,
		HTML:       htmlBody,
		MessageID:  messageID,
		ReceivedAt: receivedAt.UTC().Format(time.RFC3339),
		RawPayload: fmt.Sprintf("From: %s\nSubject: %s\nMessage-ID: %s\n\n%s", from, subject, messageID, body),
	}
}

func extractEmailBodies(contentType, transferEncoding, contentDisposition string, r io.Reader) (plain string, html string) {
	if contentDisposition != "" {
		if disp, _, err := mime.ParseMediaType(contentDisposition); err == nil && strings.EqualFold(disp, "attachment") {
			return "", ""
		}
	}
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		b, _ := io.ReadAll(io.LimitReader(r, 256*1024))
		return string(b), ""
	}

	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return "", ""
		}
		mr := multipart.NewReader(r, boundary)
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			pPlain, pHTML := extractEmailBodies(
				part.Header.Get("Content-Type"),
				part.Header.Get("Content-Transfer-Encoding"),
				part.Header.Get("Content-Disposition"),
				part,
			)
			if plain == "" && pPlain != "" {
				plain = pPlain
			}
			if html == "" && pHTML != "" {
				html = pHTML
			}
			_ = part.Close()
		}
		return plain, html
	}

	// Ignore non-text parts (images, PDFs, calendars, binary attachments)
	if !strings.EqualFold(mediaType, "text/plain") && !strings.EqualFold(mediaType, "text/html") {
		return "", ""
	}

	decodedReader := decodeTransferEncoding(transferEncoding, r)
	rawBytes, _ := io.ReadAll(io.LimitReader(decodedReader, 512*1024))
	text := decodeCharsetBytes(params["charset"], rawBytes)

	if strings.EqualFold(mediaType, "text/html") {
		return "", text
	}
	return text, ""
}

func decodeTransferEncoding(enc string, r io.Reader) io.Reader {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		return base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		return quotedprintable.NewReader(r)
	default:
		return r
	}
}

func decodeCharsetBytes(charset string, b []byte) string {
	cr, err := charsetReader(charset, bytes.NewReader(b))
	if err != nil || cr == nil {
		return string(b)
	}
	out, err := io.ReadAll(cr)
	if err != nil {
		return string(b)
	}
	return string(out)
}

func charsetReader(charset string, input io.Reader) (io.Reader, error) {
	cs := strings.ToLower(strings.TrimSpace(charset))
	switch cs {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return input, nil
	case "shift_jis", "shift-jis", "sjis", "cp932", "windows-31j", "x-sjis":
		return transform.NewReader(input, japanese.ShiftJIS.NewDecoder()), nil
	case "iso-2022-jp":
		return transform.NewReader(input, japanese.ISO2022JP.NewDecoder()), nil
	case "euc-jp", "eucjp":
		return transform.NewReader(input, japanese.EUCJP.NewDecoder()), nil
	case "big5", "big-5", "big5-hkscs", "cp950":
		return transform.NewReader(input, traditionalchinese.Big5.NewDecoder()), nil
	case "gbk", "gb2312", "cp936", "x-gbk":
		return transform.NewReader(input, simplifiedchinese.GBK.NewDecoder()), nil
	case "gb18030":
		return transform.NewReader(input, simplifiedchinese.GB18030.NewDecoder()), nil
	default:
		return input, nil
	}
}
