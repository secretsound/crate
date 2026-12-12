package email

// Preset is a starting point for an IMAP account. iCloud here is iCloud Mail
// only; iCloud Drive is not a supported cloud source.
type Preset struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"`
	Help     string `json:"help"`
}

// Presets lists mailbox providers the setup wizard offers.
func Presets() []Preset {
	return []Preset{
		{ID: "gmail", Name: "Gmail", Host: "imap.gmail.com", Port: 993, Security: SecurityTLS,
			Help: "Turn on IMAP in Gmail settings. If 2-step verification is on, create an app password and use that instead of your account password."},
		{ID: "outlook", Name: "Outlook", Host: "outlook.office365.com", Port: 993, Security: SecurityTLS,
			Help: "Works with Outlook.com and Microsoft 365. Use an app password when two-step verification is on."},
		{ID: "icloud", Name: "iCloud Mail", Host: "imap.mail.me.com", Port: 993, Security: SecurityTLS,
			Help: "Create an app-specific password at appleid.apple.com. This imports mail only; iCloud Drive is not supported."},
		{ID: "fastmail", Name: "Fastmail", Host: "imap.fastmail.com", Port: 993, Security: SecurityTLS,
			Help: "Use an app password from Fastmail settings. Plus addressing (you+tag@fastmail.com) can map to tags."},
		{ID: "yahoo", Name: "Yahoo Mail", Host: "imap.mail.yahoo.com", Port: 993, Security: SecurityTLS,
			Help: "Yahoo requires an app password from the account security page."},
		{ID: "custom", Name: "Other IMAP server", Host: "", Port: 993, Security: SecurityTLS,
			Help: "Any provider that speaks IMAP."},
	}
}
