CREATE TABLE IF NOT EXISTS csv_profiles (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    encoding TEXT NOT NULL DEFAULT 'auto',
    delimiter TEXT NOT NULL DEFAULT ',',
    skip_rows INTEGER NOT NULL DEFAULT 0,
    date_column TEXT NOT NULL,
    merchant_column TEXT NOT NULL,
    amount_column TEXT NOT NULL,
    type_column TEXT NOT NULL DEFAULT '',
    expense_type_values TEXT NOT NULL DEFAULT '',
    currency TEXT NOT NULL DEFAULT 'USD',
    payment_method TEXT NOT NULL DEFAULT '',
    sign_mode TEXT NOT NULL DEFAULT 'positive_expense',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
