package models

import "time"

type Admin struct {
	ID                 int64
	Username           string
	PasswordHash       string
	MustChangePassword bool
	Disabled           bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
	LastLoginAt        *time.Time
}

type SiteSettings struct {
	ID                    int64
	Initialized           bool
	SiteName              string
	SiteDescription       string
	FooterHTML            string
	SEOTitle              string
	SEODescription        string
	SEOKeywords           string
	PublicBaseURL         string
	DefaultAccessMode     string
	DefaultHotlinkPolicy  string
	DefaultGeoPolicyMode  string
	DefaultGeoCountries   string
	DefaultRequireConfirm bool
	UploadMaxBytes        int64
	AllowedMIMEs          string
	UploadRateLimitPerMin int
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

type CaptchaSettings struct {
	ID        int64
	Enabled   bool
	Provider  string
	SiteKey   string
	SecretKey string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type TelegramSettings struct {
	ID             int64
	GatewayBaseURL string
	BotToken       string
	ChatID         string
	LastTestStatus string
	LastTestDetail string
	LastTestAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type CloudflareSettings struct {
	ID              int64
	CacheEnabled    bool
	CacheTTLSeconds int
	PurgeEnabled    bool
	ZoneID          string
	APIToken        string
	Host            string
	LastTestStatus  string
	LastTestDetail  string
	LastTestAt      *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type Image struct {
	ID                string
	BatchID           string
	OriginalFilename  string
	MIMEType          string
	SizeBytes         int64
	SHA256            string
	Width             int
	Height            int
	TelegramChatID    string
	TelegramMessageID int64
	TelegramFileID    string
	TelegramUniqueID  string
	AccessMode        string
	GeoPolicyMode     string
	GeoCountries      string
	HotlinkPolicy     string
	RequireConfirm    bool
	SensitiveMode     string
	SensitiveReason   string
	SensitiveNote     string
	DeletedAt         *time.Time
	DeleteReason      string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type UploadBatch struct {
	ID        string
	SourceIP  string
	UserAgent string
	CreatedAt time.Time
}

type Session struct {
	ID         int64
	AdminID    int64
	TokenHash  string
	CSRFToken  string
	ExpiresAt  time.Time
	CreatedAt  time.Time
	LastSeenAt time.Time
	IP         string
	UserAgent  string
}

type AuditLog struct {
	ID         int64
	AdminID    *int64
	Action     string
	TargetType string
	TargetID   string
	Status     string
	Detail     string
	IP         string
	CreatedAt  time.Time
}

type ChannelTestResult struct {
	BotUsername string
	BotID       int64
	ChatTitle   string
	ChatID      string
	Success     bool
	Message     string
}
