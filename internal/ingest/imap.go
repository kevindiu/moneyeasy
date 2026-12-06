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
	"sort"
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
	_, err := p.TestAccountConnectionWithFolders(ctx, acc)
	return err
}

// TestAccountConnectionWithFolders verifies IMAP credentials and returns available mailbox folders via IMAP LIST.
func (p *IMAPPoller) TestAccountConnectionWithFolders(ctx context.Context, acc domain.IMAPAccount) ([]string, error) {
	eff := applyAccountEnvFallback(acc)
	if eff.Host == "" || eff.Username == "" || eff.Password == "" {
		return nil, fmt.Errorf("IMAP host, username, and password are required")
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
		return nil, err
	}
	defer client.Close()

	if err := client.Login(eff.Username, eff.Password).Wait(); err != nil {
		return nil, fmt.Errorf("imap login: %w", err)
	}
	var folders []string
	if listData, listErr := client.List("", "*", nil).Collect(); listErr == nil {
		seen := make(map[string]struct{}, len(listData))
		for _, m := range listData {
			name := strings.TrimSpace(m.Mailbox)
			if name == "" {
				continue
			}
			if _, ok := seen[name]; !ok {
				seen[name] = struct{}{}
				folders = append(folders, name)
			}
		}
		sort.Strings(folders)
	}
	if _, err := client.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return folders, fmt.Errorf("select %s: %w", folder, err)
	}
	_ = client.Logout().Wait()
	return folders, nil
}

// SyncNow fetches new emails across all enabled IMAP accounts.
func (p *IMAPPoller) SyncNow(ctx context.Context) (int, error) {
	return p.syncAccounts(ctx, "", 0)
}

// SyncNowWithDays backfills emails from the last sinceDays days across all enabled accounts.
func (p *IMAPPoller) SyncNowWithDays(ctx context.Context, sinceDays int) (int, error) {
	return p.syncAccounts(ctx, "", sinceDays)
}

// SyncAccount fetches new emails for a single specified IMAP account ID (even if background polling is disabled on it).
func (p *IMAPPoller) SyncAccount(ctx context.Context, accountID string) (int, error) {
	return p.syncAccounts(ctx, strings.TrimSpace(accountID), 0)
}

// SyncAccountWithDays backfills emails from the last sinceDays days for a single IMAP account ID.
func (p *IMAPPoller) SyncAccountWithDays(ctx context.Context, accountID string, sinceDays int) (int, error) {
	return p.syncAccounts(ctx, strings.TrimSpace(accountID), sinceDays)
}

func (p *IMAPPoller) syncAccounts(ctx context.Context, targetAccountID string, sinceDays int) (int, error) {
	if !p.mu.TryLock() {
		return 0, fmt.Errorf("IMAP sync already in progress")
	}
	defer p.mu.Unlock()

	if sinceDays < 0 {
		sinceDays = 0
	}
	if sinceDays > 90 {
		sinceDays = 90
	}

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
	statusUpdates := make(map[string]domain.IMAPAccount)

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
		n, updatedAcc, err := p.syncOneAccount(ctx, acc, cfg.SenderWhitelist, cfg.SubjectKeywords, sinceDays)
		statusUpdates[updatedAcc.ID] = updatedAcc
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

	// Re-read latest email settings before saving so concurrent Web UI edits are never clobbered.
	var latest domain.EmailSettings
	if err := p.store.GetSetting(ctx, "email", &latest); err == nil {
		latest.NormalizeAccounts()
		for i := range latest.Accounts {
			if upd, ok := statusUpdates[latest.Accounts[i].ID]; ok {
				if upd.LastUID > latest.Accounts[i].LastUID || (upd.UIDValidity != 0 && upd.UIDValidity != latest.Accounts[i].UIDValidity) {
					latest.Accounts[i].LastUID = upd.LastUID
				}
				if upd.UIDValidity != 0 {
					latest.Accounts[i].UIDValidity = upd.UIDValidity
				}
				latest.Accounts[i].LastSyncAt = upd.LastSyncAt
				latest.Accounts[i].LastError = upd.LastError
			}
		}
		if len(latest.Accounts) > 0 {
			latest.LastUID = latest.Accounts[0].LastUID
			latest.LastSyncAt = latest.Accounts[0].LastSyncAt
			latest.LastError = latest.Accounts[0].LastError
		}
		_ = p.store.SaveSetting(ctx, "email", latest)
	}

	if len(errs) > 0 && len(errs) == attempted {
		return totalProcessed, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return totalProcessed, nil
}

func (p *IMAPPoller) syncOneAccount(ctx context.Context, acc domain.IMAPAccount, globalWhitelist, globalKeywords []string, sinceDays int) (int, domain.IMAPAccount, error) {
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
	if sinceDays > 0 {
		criteria.Since = time.Now().AddDate(0, 0, -sinceDays)
	} else if lastUID > 0 {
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
		if sinceDays > 0 || uint32(u) > lastUID {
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
	sort.Slice(filtered, func(i, j int) bool { return filtered[i] < filtered[j] })
	maxBatch := imapMaxBatchPerSync
	if sinceDays > 0 {
		maxBatch = 60
	}
	if len(filtered) > maxBatch {
		filtered = filtered[:maxBatch]
	}

	// Lightweight ENVELOPE pre-filter when sender whitelist or subject keywords are configured
	effWhitelist := acc.SenderWhitelist
	if len(effWhitelist) == 0 {
		effWhitelist = globalWhitelist
	}
	effKeywords := acc.SubjectKeywords
	if len(effKeywords) == 0 {
		effKeywords = globalKeywords
	}

	maxUID := lastUID
	toFetch := filtered
	if len(effWhitelist) > 0 || len(effKeywords) > 0 {
		var envSet imap.UIDSet
		envSet.AddNum(filtered...)
		if envMsgs, envErr := client.Fetch(envSet, &imap.FetchOptions{UID: true, Envelope: true}).Collect(); envErr == nil {
			matched := make([]imap.UID, 0, len(envMsgs))
			for _, em := range envMsgs {
				fromStr := formatEnvelopeFrom(em.Envelope)
				subjStr := ""
				if em.Envelope != nil {
					subjStr = em.Envelope.Subject
				}
				if skip, _ := checkEmailWhitelist(domain.EmailSettings{
					SenderWhitelist: effWhitelist,
					SubjectKeywords: effKeywords,
				}, fromStr, subjStr); skip {
					if uint32(em.UID) > maxUID {
						maxUID = uint32(em.UID)
					}
					continue
				}
				matched = append(matched, em.UID)
			}
			sort.Slice(matched, func(i, j int) bool { return matched[i] < matched[j] })
			toFetch = matched
		}
	}

	if len(toFetch) == 0 {
		acc.LastUID = maxUID
		acc.LastSyncAt = &now
		acc.LastError = ""
		_ = client.Logout().Wait()
		return 0, acc, nil
	}

	var fetchSet imap.UIDSet
	fetchSet.AddNum(toFetch...)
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

	sort.Slice(msgs, func(i, j int) bool { return msgs[i].UID < msgs[j].UID })
	processed := 0
	hitErr := false
	for _, msg := range msgs {
		if ctx.Err() != nil {
			break
		}
		rawBytes := msg.FindBodySection(bodySection)
		if len(rawBytes) == 0 {
			if !hitErr && uint32(msg.UID) > maxUID {
				maxUID = uint32(msg.UID)
			}
			continue
		}
		emailIn := parseRawMIMEMessage(rawBytes, msg.InternalDate)
		emailIn.SenderWhitelist = acc.SenderWhitelist
		emailIn.SubjectKeywords = acc.SubjectKeywords
		if _, err := p.pipeline.ProcessEmail(ctx, emailIn); err != nil {
			log.Printf("imap[%s]: process uid %d error: %v", acc.Name, msg.UID, err)
			hitErr = true
			continue
		}
		processed++
		if !hitErr && uint32(msg.UID) > maxUID {
			maxUID = uint32(msg.UID)
		}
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

func formatEnvelopeFrom(env *imap.Envelope) string {
	if env == nil || len(env.From) == 0 {
		return ""
	}
	var parts []string
	for _, addr := range env.From {
		email := addr.Addr()
		if addr.Name != "" && email != "" {
			parts = append(parts, addr.Name+" <"+email+">")
		} else if email != "" {
			parts = append(parts, email)
		} else if addr.Name != "" {
			parts = append(parts, addr.Name)
		}
	}
	return strings.Join(parts, ", ")
}

func containsDigit(s string) bool {
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= '０' && r <= '９') {
			return true
		}
	}
	return false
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
	body := strings.TrimSpace(plainBody)
	if strings.TrimSpace(htmlBody) != "" {
		stripped := stripHTMLTags(htmlBody)
		if body == "" ||
			(!containsDigit(body) && containsDigit(stripped)) ||
			(len([]rune(body)) < 120 && len([]rune(stripped)) > len([]rune(body))+20) {
			body = stripped
		}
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
