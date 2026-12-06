package ingest

import (
	"log"
	"regexp"
	"strings"

	"github.com/kevindiu/moneyeasy/internal/domain"
)

// MatchPattern evaluates a rule pattern against target text using contains, exact, or regex.
func MatchPattern(pattern, matchType, text string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" || text == "" {
		return false
	}
	switch strings.ToLower(matchType) {
	case "exact":
		return strings.EqualFold(strings.TrimSpace(text), pattern)
	case "regex":
		re, err := regexp.Compile("(?i)" + pattern)
		if err != nil {
			log.Printf("rules: invalid regex %q: %v", pattern, err)
			return false
		}
		return re.MatchString(text)
	default: // contains
		return strings.Contains(strings.ToLower(text), strings.ToLower(pattern))
	}
}

func scopeMatches(ruleScope, targetScope string) bool {
	if ruleScope == "" || ruleScope == "all" {
		return true
	}
	return strings.EqualFold(ruleScope, targetScope)
}

// EvaluatePreFilters evaluates app_whitelist, app_blacklist, and keyword_blacklist rules before calling the LLM.
func EvaluatePreFilters(rules []domain.Rule, scope, appName, text string) (skip bool, reason string) {
	// 1. If any enabled app_whitelist rules exist for this scope, appName must match at least one.
	hasWhitelist := false
	whitelistMatched := false
	for _, r := range rules {
		if !r.Enabled || !scopeMatches(r.Scope, scope) || r.RuleType != "app_whitelist" {
			continue
		}
		hasWhitelist = true
		if MatchPattern(r.Pattern, r.MatchType, appName) {
			whitelistMatched = true
			break
		}
	}
	if hasWhitelist && !whitelistMatched {
		return true, "Rule: app not in whitelist (" + appName + ")"
	}

	// 2. Check app_blacklist and keyword_blacklist in priority order.
	for _, r := range rules {
		if !r.Enabled || !scopeMatches(r.Scope, scope) {
			continue
		}
		switch r.RuleType {
		case "app_blacklist":
			if appName != "" && MatchPattern(r.Pattern, r.MatchType, appName) {
				return true, ruleReason(r, "App blacklist: "+r.Name)
			}
		case "keyword_blacklist":
			if MatchPattern(r.Pattern, r.MatchType, text) {
				return true, ruleReason(r, "Keyword blacklist: "+r.Name)
			}
		}
	}

	return false, ""
}

// EvaluateCategorizeRuleAction checks enabled categorize rules and returns the full RuleAction on first match.
func EvaluateCategorizeRuleAction(rules []domain.Rule, scope, merchant, rawText string) (domain.RuleAction, bool) {
	for _, r := range rules {
		if !r.Enabled || !scopeMatches(r.Scope, scope) || r.RuleType != "categorize" {
			continue
		}
		if (merchant != "" && MatchPattern(r.Pattern, r.MatchType, merchant)) ||
			(rawText != "" && MatchPattern(r.Pattern, r.MatchType, rawText)) {
			return r.Action, true
		}
	}
	return domain.RuleAction{}, false
}

// EvaluateCategorizeRules checks enabled categorize rules against merchant name or raw text.
func EvaluateCategorizeRules(rules []domain.Rule, scope, merchant, rawText string) (categoryID, paymentMethod string, matched bool) {
	act, ok := EvaluateCategorizeRuleAction(rules, scope, merchant, rawText)
	if !ok {
		return "", "", false
	}
	return act.CategoryID, act.PaymentMethod, true
}

func ruleReason(r domain.Rule, fallback string) string {
	if strings.TrimSpace(r.Action.Reason) != "" {
		return "Rule (" + r.Name + "): " + r.Action.Reason
	}
	return fallback
}
