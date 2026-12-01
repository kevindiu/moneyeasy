package domain

import "strings"

// RegionPreset defines a regional starter bundle (currency, timezone, payment methods, instructions, CSV profiles).
type RegionPreset struct {
	ID                 string       `json:"id"`
	Name               string       `json:"name"`
	Description        string       `json:"description"`
	DefaultCurrency    string       `json:"default_currency"`
	Timezone           string       `json:"timezone"`
	PaymentMethods     []string     `json:"payment_methods"`
	CustomInstructions string       `json:"custom_instructions"`
	SenderWhitelist    []string     `json:"sender_whitelist"`
	CSVProfiles        []CSVProfile `json:"csv_profiles"`
}

// BuiltinRegionPresets returns built-in single-currency regional presets.
func BuiltinRegionPresets() []RegionPreset {
	return []RegionPreset{
		{
			ID:              "hk",
			Name:            "香港 (HKD)",
			Description:     "港幣 HKD · Asia/Hong_Kong · 轉數快 / 八達通 / PayMe / AlipayHK",
			DefaultCurrency: "HKD",
			Timezone:        "Asia/Hong_Kong",
			PaymentMethods:  []string{"FPS 轉數快", "Octopus 八達通", "PayMe", "AlipayHK", "Credit Card", "Apple Pay", "Cash"},
			CustomInstructions: "FPS 轉帳俾自己戶口、八達通增值或 OTP 驗證碼通知唔算支出 (is_expense=false)，銀行扣款或商戶消費先算支出；如有退款請設 tx_type=refund。",
			SenderWhitelist: []string{"hsbc", "hangseng", "bochk", "citi", "dbs", "sc.com", "mox", "za.group", "payme", "alipayhk", "apple"},
			CSVProfiles: []CSVProfile{
				{
					ID:             "csv_hk_generic",
					Name:           "香港銀行 / 信用卡通用 CSV",
					Encoding:       "auto",
					Delimiter:      ",",
					SkipRows:       0,
					DateColumn:     "Date",
					MerchantColumn: "Description",
					AmountColumn:   "Amount",
					Currency:       "HKD",
					PaymentMethod:  "Credit Card",
					SignMode:       "positive_expense",
				},
			},
		},
		{
			ID:              "jp",
			Name:            "日本 (JPY)",
			Description:     "日圓 JPY · Asia/Tokyo · PayPay / Suica / Rakuten / SMBC",
			DefaultCurrency: "JPY",
			Timezone:        "Asia/Tokyo",
			PaymentMethods:  []string{"PayPay", "Credit Card", "Suica / IC", "Apple Pay", "Cash"},
			CustomInstructions: "PayPay 增值/チャージ、點數回贈(ポイント付与)、或 OTP 驗證碼通知唔算支出 (is_expense=false)。銀行扣款成功或商店消費通知先算支出。",
			SenderWhitelist: []string{"paypay", "smbc-card", "rakuten-card", "amazon", "apple"},
			CSVProfiles: []CSVProfile{
				{
					ID:                "csv_paypay_jp",
					Name:              "PayPay CSV (日本)",
					Encoding:          "auto",
					Delimiter:         ",",
					SkipRows:          0,
					DateColumn:        "取引日",
					MerchantColumn:    "取引先",
					AmountColumn:      "出金金額（円）",
					TypeColumn:        "取引内容",
					ExpenseTypeValues: "支払い",
					Currency:          "JPY",
					PaymentMethod:     "PayPay",
					SignMode:          "positive_expense",
				},
				{
					ID:             "csv_rakuten_jp",
					Name:           "樂天卡 Rakuten Card CSV",
					Encoding:       "auto",
					Delimiter:      ",",
					SkipRows:       0,
					DateColumn:     "利用日",
					MerchantColumn: "利用店名・商品名",
					AmountColumn:   "利用金額",
					Currency:       "JPY",
					PaymentMethod:  "Rakuten Card",
					SignMode:       "positive_expense",
				},
				{
					ID:             "csv_smbc_jp",
					Name:           "SMBC 三井住友卡 CSV",
					Encoding:       "auto",
					Delimiter:      ",",
					SkipRows:       1,
					DateColumn:     "0",
					MerchantColumn: "1",
					AmountColumn:   "2",
					Currency:       "JPY",
					PaymentMethod:  "SMBC Card",
					SignMode:       "positive_expense",
				},
			},
		},
		{
			ID:              "tw",
			Name:            "台灣 (TWD)",
			Description:     "新台幣 TWD · Asia/Taipei · LINE Pay / 街口支付 / 悠遊卡",
			DefaultCurrency: "TWD",
			Timezone:        "Asia/Taipei",
			PaymentMethods:  []string{"LINE Pay", "街口支付", "悠遊卡", "Credit Card", "Apple Pay", "Cash"},
			CustomInstructions: "儲值、轉帳俾自己、紅利點數通知或 OTP 驗證碼唔算支出 (is_expense=false)。實際消費扣款先記為支出；退款請設 tx_type=refund。",
			SenderWhitelist: []string{"linepay", "jkopay", "cathaybk", "ctbcbank", "esunbank", "taishin", "apple"},
			CSVProfiles: []CSVProfile{
				{
					ID:             "csv_tw_generic",
					Name:           "台灣銀行 / 信用卡通用 CSV",
					Encoding:       "auto",
					Delimiter:      ",",
					SkipRows:       0,
					DateColumn:     "Date",
					MerchantColumn: "Merchant",
					AmountColumn:   "Amount",
					Currency:       "TWD",
					PaymentMethod:  "Credit Card",
					SignMode:       "positive_expense",
				},
			},
		},
		{
			ID:              "global",
			Name:            "通用 / 國際 (USD)",
			Description:     "美元 USD · UTC · Credit Card / Debit Card / Apple Pay / Google Pay",
			DefaultCurrency: "USD",
			Timezone:        "UTC",
			PaymentMethods:  []string{"Credit Card", "Debit Card", "Apple Pay", "Google Pay", "Bank Transfer", "Cash"},
			CustomInstructions: "OTPs, login alerts, promotional messages, and internal self-transfers are not expenses (is_expense=false). Record refunds with tx_type=refund and salary/deposits with tx_type=income.",
			SenderWhitelist: []string{"chase", "amex", "citi", "stripe", "paypal", "amazon", "apple"},
			CSVProfiles: []CSVProfile{
				{
					ID:             "csv_generic",
					Name:           "Generic Card / Bank CSV",
					Encoding:       "auto",
					Delimiter:      ",",
					SkipRows:       0,
					DateColumn:     "Date",
					MerchantColumn: "Merchant",
					AmountColumn:   "Amount",
					Currency:       "USD",
					PaymentMethod:  "Credit Card",
					SignMode:       "positive_expense",
				},
			},
		},
	}
}

// FindRegionPreset looks up a built-in region preset by ID (case-insensitive).
func FindRegionPreset(id string) (*RegionPreset, bool) {
	needle := strings.ToLower(strings.TrimSpace(id))
	for _, p := range BuiltinRegionPresets() {
		if p.ID == needle {
			copyPreset := p
			return &copyPreset, true
		}
	}
	return nil, false
}
