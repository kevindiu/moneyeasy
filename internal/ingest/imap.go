package ingest

import (
	"bytes"
	"context"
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
	"golang.org/x/text/transform"
)

// IMAPPoller periodically polls an IMAP mailbox for incoming expense emails.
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
			cfg = applyIMAPEnvFallback(cfg)
			if !cfg.IMAPEnabled || cfg.IMAPHost == "" || cfg.IMAPUsername == "" || cfg.IMAPPassword == "" {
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

// TestConnection verifies IMAP TLS dial, login, and folder selection.
func (p *IMAPPoller) TestConnection(ctx context.Context, cfg domain.EmailSettings) error {
	cfg = applyIMAPEnvFallback(cfg)
	if cfg.IMAPHost == "" || cfg.IMAPUsername == "" || cfg.IMAPPassword == "" {
		return fmt.Errorf("IMAP host, username, and password are required")
	}
	port := cfg.IMAPPort
	if port <= 0 {
		port = 993
	}
	folder := cfg.IMAPFolder
	if folder == "" {
		folder = "INBOX"
	}

	addr := net.JoinHostPort(cfg.IMAPHost, strconv.Itoa(port))
	client, err := imapclient.DialTLS(addr, nil)
	if err != nil {
		return fmt.Errorf("dial tls %s: %w", addr, err)
	}
	defer client.Close()

	if err := client.Login(cfg.IMAPUsername, cfg.IMAPPassword).Wait(); err != nil {
		return fmt.Errorf("imap login: %w", err)
	}
	if _, err := client.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return fmt.Errorf("select %s: %w", folder, err)
	}
	_ = client.Logout().Wait()
	return nil
}

// SyncNow fetches new emails since LastUID (or recent 7 days / max 20 messages on first sync).
func (p *IMAPPoller) SyncNow(ctx context.Context) (int, error) {
	if !p.mu.TryLock() {
		return 0, fmt.Errorf("IMAP sync already in progress")
	}
	defer p.mu.Unlock()

	var cfg domain.EmailSettings
	if err := p.store.GetSetting(ctx, "email", &cfg); err != nil {
		return 0, err
	}
	effective := applyIMAPEnvFallback(cfg)
	if effective.IMAPHost == "" || effective.IMAPUsername == "" || effective.IMAPPassword == "" {
		return 0, fmt.Errorf("IMAP credentials not configured")
	}
	port := effective.IMAPPort
	if port <= 0 {
		port = 993
	}
	folder := effective.IMAPFolder
	if folder == "" {
		folder = "INBOX"
	}

	addr := net.JoinHostPort(effective.IMAPHost, strconv.Itoa(port))
	client, err := imapclient.DialTLS(addr, nil)
	if err != nil {
		p.recordSyncStatus(ctx, cfg, cfg.LastUID, err)
		return 0, fmt.Errorf("dial tls %s: %w", addr, err)
	}
	defer client.Close()

	if err := client.Login(effective.IMAPUsername, effective.IMAPPassword).Wait(); err != nil {
		p.recordSyncStatus(ctx, cfg, cfg.LastUID, err)
		return 0, fmt.Errorf("login: %w", err)
	}
	if _, err := client.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		p.recordSyncStatus(ctx, cfg, cfg.LastUID, err)
		return 0, fmt.Errorf("select %s: %w", folder, err)
	}

	var criteria imap.SearchCriteria
	if cfg.LastUID > 0 {
		var uidSet imap.UIDSet
		uidSet.AddRange(imap.UID(cfg.LastUID+1), 0)
		criteria.UID = []imap.UIDSet{uidSet}
	} else {
		criteria.Since = time.Now().AddDate(0, 0, -7)
	}

	searchData, err := client.UIDSearch(&criteria, nil).Wait()
	if err != nil {
		p.recordSyncStatus(ctx, cfg, cfg.LastUID, err)
		return 0, fmt.Errorf("uid search: %w", err)
	}

	uids := searchData.AllUIDs()
	filtered := make([]imap.UID, 0, len(uids))
	for _, u := range uids {
		if uint32(u) > cfg.LastUID {
			filtered = append(filtered, u)
		}
	}
	if len(filtered) == 0 {
		p.recordSyncStatus(ctx, cfg, cfg.LastUID, nil)
		_ = client.Logout().Wait()
		return 0, nil
	}
	if cfg.LastUID == 0 && len(filtered) > 20 {
		filtered = filtered[len(filtered)-20:]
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
		p.recordSyncStatus(ctx, cfg, cfg.LastUID, err)
		return 0, fmt.Errorf("fetch: %w", err)
	}
	_ = client.Logout().Wait()

	maxUID := cfg.LastUID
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
		if _, err := p.pipeline.ProcessEmail(ctx, emailIn); err != nil {
			log.Printf("imap: process uid %d error: %v", msg.UID, err)
			continue
		}
		processed++
	}

	p.recordSyncStatus(ctx, cfg, maxUID, nil)
	return processed, nil
}

func (p *IMAPPoller) recordSyncStatus(ctx context.Context, cfg domain.EmailSettings, lastUID uint32, syncErr error) {
	now := time.Now().UTC()
	cfg.LastUID = lastUID
	cfg.LastSyncAt = &now
	if syncErr != nil {
		cfg.LastError = syncErr.Error()
	} else {
		cfg.LastError = ""
	}
	_ = p.store.SaveSetting(ctx, "email", cfg)
}

func applyIMAPEnvFallback(cfg domain.EmailSettings) domain.EmailSettings {
	if cfg.IMAPPassword == "" {
		if v := os.Getenv("IMAP_PASSWORD"); v != "" {
			cfg.IMAPPassword = v
		}
	}
	return cfg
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

	plainBody, htmlBody := extractEmailBodies(msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Body)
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

func extractEmailBodies(contentType, transferEncoding string, r io.Reader) (plain string, html string) {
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
			pPlain, pHTML := extractEmailBodies(part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part)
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
	default:
		return input, nil
	}
}
