package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/kevindiu/moneyeasy/internal/db"
	"github.com/kevindiu/moneyeasy/internal/domain"
	"github.com/kevindiu/moneyeasy/internal/llm"
)

func buildCombinedText(in PushInput) string {
	parts := make([]string, 0, 3)
	if t := strings.TrimSpace(in.Title); t != "" {
		parts = append(parts, t)
	}
	if b := strings.TrimSpace(in.Body); b != "" {
		parts = append(parts, b)
	}
	if x := strings.TrimSpace(in.Text); x != "" && x != in.Body {
		parts = append(parts, x)
	}
	return strings.Join(parts, "\n")
}

func hashPayload(source, appName, text string) string {
	h := sha256.New()
	h.Write([]byte(strings.ToLower(source)))
	h.Write([]byte("|"))
	h.Write([]byte(strings.ToLower(strings.TrimSpace(appName))))
	h.Write([]byte("|"))
	h.Write([]byte(strings.TrimSpace(text)))
	return hex.EncodeToString(h.Sum(nil))
}

func applyLLMEnvFallback(cfg domain.LLMSettings) domain.LLMSettings {
	return llm.ApplyEnvFallback(cfg)
}

func matchCategoryByName(cats []domain.Category, suggestion string) string {
	suggestion = strings.TrimSpace(suggestion)
	if suggestion != "" {
		for _, c := range cats {
			if strings.EqualFold(c.Name, suggestion) || strings.EqualFold(c.ID, suggestion) {
				return c.ID
			}
		}
		for _, c := range cats {
			if strings.Contains(strings.ToLower(c.Name), strings.ToLower(suggestion)) ||
				strings.Contains(strings.ToLower(suggestion), strings.ToLower(c.Name)) {
				return c.ID
			}
		}
	}
	for _, c := range cats {
		if c.ID == "cat_other" || c.Name == "其他" {
			return c.ID
		}
	}
	if len(cats) > 0 {
		return cats[len(cats)-1].ID
	}
	return ""
}

func parseFlexibleTime(raw string, loc *time.Location, fallback time.Time) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	if loc == nil {
		loc = time.UTC
	}
	layouts := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006/01/02 15:04:05",
		"2006/01/02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if layout == time.RFC3339 || layout == time.RFC3339Nano {
			if t, err := time.Parse(layout, raw); err == nil {
				return t.UTC()
			}
		} else {
			if t, err := time.ParseInLocation(layout, raw, loc); err == nil {
				return t.UTC()
			}
		}
	}
	return fallback
}

func loadLocation(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

func appLabel(app string) string {
	if app == "" {
		return "Push"
	}
	return app
}

func merchantWithBranch(merchant, branch string) string {
	m := strings.TrimSpace(merchant)
	b := strings.TrimSpace(branch)
	if b == "" {
		return m
	}
	if m == "" {
		return b
	}
	return m + "（" + b + "）"
}

func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "…"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func checkEmailWhitelist(cfg domain.EmailSettings, from, subject string) (bool, string) {
	if len(cfg.SenderWhitelist) > 0 {
		fromLower := strings.ToLower(from)
		matched := false
		for _, allowed := range cfg.SenderWhitelist {
			allowed = strings.TrimSpace(strings.ToLower(allowed))
			if allowed != "" && strings.Contains(fromLower, allowed) {
				matched = true
				break
			}
		}
		if !matched {
			return true, "寄件人唔在白名單內 (" + from + ")"
		}
	}
	if len(cfg.SubjectKeywords) > 0 {
		subjLower := strings.ToLower(subject)
		matched := false
		for _, kw := range cfg.SubjectKeywords {
			kw = strings.TrimSpace(strings.ToLower(kw))
			if kw != "" && strings.Contains(subjLower, kw) {
				matched = true
				break
			}
		}
		if !matched {
			return true, "主旨未包含指定關鍵字"
		}
	}
	return false, ""
}

var htmlNoiseBlockRe = regexp.MustCompile(`(?is)<(style|script|head)[^>]*>.*?</(style|script|head)>`)

func stripHTMLTags(htmlStr string) string {
	cleaned := htmlNoiseBlockRe.ReplaceAllString(htmlStr, " ")
	var b strings.Builder
	inTag := false
	for _, r := range cleaned {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
			b.WriteRune(' ')
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	unescaped := html.UnescapeString(b.String())
	fields := strings.Fields(unescaped)
	out := strings.Join(fields, " ")
	runes := []rune(out)
	if len(runes) > 8000 {
		return string(runes[:8000])
	}
	return out
}

// IsNotFound checks for store ErrNotFound.
func IsNotFound(err error) bool {
	return errors.Is(err, db.ErrNotFound)
}

func normalizeMerchantKey(s string) string {
	r := strings.NewReplacer(" ", "", "\t", "", "-", "", "_", "", ".", "", "'", "", "・", "", "　", "")
	return strings.ToLower(r.Replace(strings.TrimSpace(s)))
}

func merchantsFuzzyMatch(a, b string) bool {
	na := normalizeMerchantKey(a)
	nb := normalizeMerchantKey(b)
	if na == "" || nb == "" {
		return true
	}
	return na == nb || strings.Contains(na, nb) || strings.Contains(nb, na)
}

func sourceLabel(src string) string {
	switch strings.ToLower(strings.TrimSpace(src)) {
	case "push":
		return "推播"
	case "email":
		return "電郵"
	case "telegram":
		return "Telegram"
	case "manual":
		return "手動"
	case "csv":
		return "CSV"
	case "recurring":
		return "固定帳單"
	default:
		if src == "" {
			return "系統"
		}
		return src
	}
}

func txTypeTitlePrefix(txType string) string {
	switch domain.NormalizeTxType(txType) {
	case domain.TxTypeIncome:
		return "💰 已記收入"
	case domain.TxTypeRefund:
		return "↩️ 已記退款"
	case domain.TxTypeTransfer:
		return "🔄 已記轉帳"
	default:
		return "💸 已記帳"
	}
}

func formatTransactionNotifyBody(tx *domain.Transaction, loc *time.Location, source string) string {
	catIcon := strings.TrimSpace(tx.CategoryIcon)
	if catIcon == "" {
		catIcon = "🏷️"
	}
	catName := strings.TrimSpace(tx.CategoryName)
	if catName == "" {
		catName = "未分類"
	}
	lines := []string{fmt.Sprintf("%s 分類：%s", catIcon, catName)}
	if pm := strings.TrimSpace(tx.PaymentMethod); pm != "" {
		lines = append(lines, "💳 付款："+pm)
	}
	if branch := strings.TrimSpace(tx.Branch); branch != "" {
		lines = append(lines, "📍 分店："+branch)
	}
	if len(tx.Tags) > 0 {
		tags := make([]string, 0, len(tx.Tags))
		for _, t := range tx.Tags {
			if s := strings.TrimSpace(t); s != "" {
				tags = append(tags, "#"+s)
			}
		}
		if len(tags) > 0 {
			lines = append(lines, "🔖 標籤："+strings.Join(tags, " "))
		}
	}
	if loc != nil && !tx.OccurredAt.IsZero() {
		lines = append(lines, "🕒 時間："+tx.OccurredAt.In(loc).Format("01/02 15:04"))
	}
	if source != "" {
		lines = append(lines, "📱 來源："+sourceLabel(source))
	}
	return strings.Join(lines, "\n")
}
