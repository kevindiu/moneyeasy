package domain

import (
	"slices"
	"testing"
)

func TestNormalizeTxType(t *testing.T) {
	cases := map[string]string{
		"":           TxTypeExpense,
		"unknown":    TxTypeExpense,
		" EXPENSE ":  TxTypeExpense,
		"Income":     TxTypeIncome,
		"refund":     TxTypeRefund,
		" TRANSFER ": TxTypeTransfer,
	}
	for in, want := range cases {
		if got := NormalizeTxType(in); got != want {
			t.Errorf("NormalizeTxType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{" #Travel ", "food", "travel", "", "#", "  WORK  ", "#work"})
	want := []string{"Travel", "food", "WORK"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeTags = %v, want %v", got, want)
	}
}

func TestFormatAmount(t *testing.T) {
	cases := []struct {
		amount   float64
		currency string
		want     string
	}{
		{1234.56, "jpy", "1235"},
		{-500.4, "KRW", "-500"},
		{99.2, "TWD", "99"},
		{10000, "vnd", "10000"},
		{12.5, "USD", "12.50"},
		{-3.456, " hkD ", "-3.46"},
	}
	for _, tc := range cases {
		if got := FormatAmount(tc.amount, tc.currency); got != tc.want {
			t.Errorf("FormatAmount(%v, %q) = %q, want %q", tc.amount, tc.currency, got, tc.want)
		}
	}
}

func TestEmailSettingsNormalizeAccounts(t *testing.T) {
	// Legacy single-account fields migrate into Accounts with defaults.
	legacy := EmailSettings{
		IMAPEnabled:  true,
		IMAPHost:     " imap.example.com ",
		IMAPUsername: " user@example.com ",
		IMAPPassword: "secret",
		LastUID:      42,
	}
	legacy.NormalizeAccounts()
	if len(legacy.Accounts) != 1 {
		t.Fatalf("expected 1 migrated account, got %d", len(legacy.Accounts))
	}
	acc := legacy.Accounts[0]
	if acc.ID != "imap_default" || acc.Host != "imap.example.com" || acc.Port != 993 || acc.Folder != "INBOX" || acc.Name != "user@example.com" || acc.Password != "secret" || acc.LastUID != 42 {
		t.Fatalf("unexpected migrated account: %+v", acc)
	}

	// Existing accounts get missing ID, Port, Folder, Name filled in.
	multi := EmailSettings{
		Accounts: []IMAPAccount{
			{Host: "imap.a.example"},
			{ID: "custom", Username: "bob@example.com", Port: 143, Folder: "Receipts"},
		},
	}
	multi.NormalizeAccounts()
	if multi.Accounts[0].ID != "imap_1" || multi.Accounts[0].Port != 993 || multi.Accounts[0].Folder != "INBOX" || multi.Accounts[0].Name != "imap.a.example" {
		t.Fatalf("unexpected defaulted account[0]: %+v", multi.Accounts[0])
	}
	if multi.Accounts[1].ID != "custom" || multi.Accounts[1].Port != 143 || multi.Accounts[1].Folder != "Receipts" || multi.Accounts[1].Name != "bob@example.com" {
		t.Fatalf("unexpected defaulted account[1]: %+v", multi.Accounts[1])
	}
}

func TestBuiltinRegionPresets(t *testing.T) {
	presets := BuiltinRegionPresets()
	if len(presets) < 4 {
		t.Fatalf("expected at least 4 built-in presets, got %d", len(presets))
	}
	for _, id := range []string{"hk", "jp", "tw", "global"} {
		p, ok := FindRegionPreset(id)
		if !ok || p == nil || p.ID != id {
			t.Fatalf("expected preset %q to be found", id)
		}
	}
	if _, ok := FindRegionPreset("nonexistent"); ok {
		t.Fatalf("expected nonexistent preset not to be found")
	}
}
