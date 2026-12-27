package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	WorldPulseURL       string
	WorldPulseKey       string
	WorldPulseAdminKey  string
	WorldPulseSync      bool
	Port                int
	Host                string
	NodeEnv             string
	DatabaseURL         string
	PrismaConnLimit     int
	JWTAccessSecret     string
	JWTRefreshSecret    string
	CORSOrigins         []string
	RateLimitWindowMs   int
	RateLimitMax        int
	MigrationRateWinMs  int
	MigrationRateMax    int
	AuthRateWinMs       int
	AuthRateMax         int
	SecurityLevel       int
	SecurityBlockTTLMs  int
	SecurityRetainDays  int
	SecurityHashPepper  string
	TrustCloudflare     bool
	TrustProxyHops      int
	TurnstileSecretKey  string
	SecAlertTgBotToken  string
	SecAlertTgChatID    string
	SecAlertTgTopicID   string
	SecAlertCooldownMs  int
	OpsIngestURL        string
	OpsIngestSecret     string
	ExposeVersionPublic bool
	MaxDailyUploadCount int
	MaxDailyUploadMB    int
	MaxConcurrentUpload int
	MaxConcurrentBcrypt int
	WSMaxConnPerIP      int
	WSMaxConnTotal      int
	FileScanProvider    string
	AuthCookieEnabled   bool
	AuthCookieDomain    string
	MaxUploadMB         int
	StorageDriver       string
	LocalStoragePath    string
	LocalStorageBase    string
	GCSBucketName       string
	GCSProjectID        string
	S3BucketName        string
	S3Region            string
	S3Endpoint          string
	S3AccessKeyID       string
	S3SecretAccessKey   string
	S3ForcePathStyle    bool
	ArchiveS3Bucket     string
	ArchiveS3Region     string
	ArchiveS3Endpoint   string
	ArchiveS3AccessKey  string
	ArchiveS3SecretKey  string
	ArchiveS3PathStyle  bool
	GDriveRootURL       string
	GDriveRootID        string
	GDriveProjectsID    string
	GDriveSAJSON        string
	MigrationKey        string
	ExtractionKey       string
	BotManagerKey       string
	BotManagerEncKey    string
	BotManagerSyncToken string
	LegacyBotRuntime       bool
	ZeroClawBaseURL        string
	ZeroClawReloadToken    string
	ZeroClawInternalToken  string
	ZeroClawInternalHeader string
	WardOrigin             string
}

func (c *Config) IsProd() bool {
	return c.NodeEnv == "production"
}

func (c *Config) AllowsOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	for _, allowed := range c.CORSOrigins {
		if allowed == origin {
			return true
		}
	}
	return false
}

func Load() (*Config, error) {
	_ = godotenv.Load()
	return LoadFromLookup(os.Getenv)
}

func LoadFromLookup(getenv func(string) string) (*Config, error) {
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	intVal := func(key string, def int) (int, error) {
		raw := strings.TrimSpace(getenv(key))
		if raw == "" {
			return def, nil
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid integer for %s", key)
		}
		return n, nil
	}
	posInt := func(key string, def int) (int, error) {
		n, err := intVal(key, def)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("expected positive integer for %s", key)
		}
		return n, nil
	}
	boolVal := func(key string, def bool) bool {
		switch strings.ToLower(strings.TrimSpace(getenv(key))) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		default:
			return def
		}
	}
	validURL := func(key, raw string, httpOnly bool) error {
		if raw == "" {
			return nil
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return fmt.Errorf("invalid URL for %s", key)
		}
		if httpOnly && u.Scheme != "http" && u.Scheme != "https" {
			return fmt.Errorf("invalid scheme for %s", key)
		}
		return nil
	}

	nodeEnv := str("NODE_ENV", "development")
	switch nodeEnv {
	case "development", "test", "production":
	default:
		return nil, fmt.Errorf("invalid NODE_ENV: %s", nodeEnv)
	}
	isProd := nodeEnv == "production"

	storageDriver := str("STORAGE_DRIVER", "local")
	switch storageDriver {
	case "local", "gcs", "s3":
	default:
		return nil, fmt.Errorf("invalid STORAGE_DRIVER: %s", storageDriver)
	}

	fileScan := str("FILE_SCAN_PROVIDER", "none")
	if fileScan != "none" && fileScan != "mock" {
		return nil, fmt.Errorf("invalid FILE_SCAN_PROVIDER: %s", fileScan)
	}

	dbURL := str("DATABASE_URL", "")
	if dbURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	jwtAccess := getenv("JWT_ACCESS_SECRET")
	if len(jwtAccess) < 16 {
		return nil, fmt.Errorf("JWT_ACCESS_SECRET must be at least 16 characters")
	}
	jwtRefresh := getenv("JWT_REFRESH_SECRET")
	if len(jwtRefresh) < 16 {
		return nil, fmt.Errorf("JWT_REFRESH_SECRET must be at least 16 characters")
	}

	port, err := posInt("PORT", 3000)
	if err != nil {
		return nil, err
	}
	prismaLimit, err := posInt("PRISMA_CONNECTION_LIMIT", 8)
	if err != nil {
		return nil, err
	}
	rateWin, err := posInt("RATE_LIMIT_WINDOW_MS", 900000)
	if err != nil {
		return nil, err
	}
	rateMax, err := posInt("RATE_LIMIT_MAX", 200)
	if err != nil {
		return nil, err
	}
	migWin, err := posInt("MIGRATION_RATE_LIMIT_WINDOW_MS", 900000)
	if err != nil {
		return nil, err
	}
	migMax, err := posInt("MIGRATION_RATE_LIMIT_MAX", 5000)
	if err != nil {
		return nil, err
	}
	authWin, err := posInt("AUTH_RATE_LIMIT_WINDOW_MS", 900000)
	if err != nil {
		return nil, err
	}
	authMax, err := posInt("AUTH_RATE_LIMIT_MAX", 10)
	if err != nil {
		return nil, err
	}
	secLevel, err := intVal("SECURITY_LEVEL", 5)
	if err != nil || secLevel > 5 {
		return nil, fmt.Errorf("SECURITY_LEVEL must be 0..5")
	}
	blockTTL, err := posInt("SECURITY_BLOCK_TTL_MS", 900000)
	if err != nil {
		return nil, err
	}
	retainDays, err := posInt("SECURITY_RETENTION_DAYS", 90)
	if err != nil {
		return nil, err
	}
	trustHops, err := intVal("TRUST_PROXY_HOPS", 2)
	if err != nil || trustHops > 10 {
		return nil, fmt.Errorf("TRUST_PROXY_HOPS must be 0..10")
	}
	alertCooldown, err := posInt("SECURITY_ALERT_COOLDOWN_MS", 60000)
	if err != nil {
		return nil, err
	}
	maxDailyCount, err := posInt("MAX_DAILY_UPLOAD_COUNT", 25)
	if err != nil {
		return nil, err
	}
	maxDailyMB, err := posInt("MAX_DAILY_UPLOAD_MB", 50)
	if err != nil {
		return nil, err
	}
	maxUploads, err := posInt("MAX_CONCURRENT_UPLOADS", 4)
	if err != nil {
		return nil, err
	}
	maxBcrypt, err := posInt("MAX_CONCURRENT_BCRYPT", 4)
	if err != nil {
		return nil, err
	}
	wsPerIP, err := posInt("WS_MAX_CONNECTIONS_PER_IP", 5)
	if err != nil {
		return nil, err
	}
	wsTotal, err := posInt("WS_MAX_CONNECTIONS_TOTAL", 300)
	if err != nil {
		return nil, err
	}
	maxUploadMB, err := posInt("MAX_UPLOAD_MB", 20)
	if err != nil {
		return nil, err
	}

	pepper := getenv("SECURITY_HASH_PEPPER")
	if len(pepper) == 0 {
		pepper = jwtAccess
	} else if len(pepper) < 16 {
		return nil, fmt.Errorf("SECURITY_HASH_PEPPER must be at least 16 characters")
	}

	pulseURL := str("WORLDPULSE_URL", "")
	if err := validURL("WORLDPULSE_URL", pulseURL, true); err != nil {
		return nil, err
	}
	opsURL := str("MORNEVEN_OPS_INGEST_URL", "")
	if err := validURL("MORNEVEN_OPS_INGEST_URL", opsURL, false); err != nil {
		return nil, err
	}
	// Inactive provider placeholders must not prevent a local-storage boot.
	s3Endpoint := ""
	if storageDriver == "s3" {
		s3Endpoint = str("S3_ENDPOINT", "")
		if err := validURL("S3_ENDPOINT", s3Endpoint, false); err != nil {
			return nil, err
		}
	}
	archiveS3Endpoint := str("ARCHIVE_S3_ENDPOINT", "")
	if err := validURL("ARCHIVE_S3_ENDPOINT", archiveS3Endpoint, false); err != nil {
		return nil, err
	}
	zeroClawURL := str("ZEROCLAW_INTERNAL_BASE_URL", "")
	if zeroClawURL != "" && !strings.HasPrefix(strings.ToLower(zeroClawURL), "http://") && !strings.HasPrefix(strings.ToLower(zeroClawURL), "https://") {
		zeroClawURL = "http://" + zeroClawURL
	}
	if err := validURL("ZEROCLAW_INTERNAL_BASE_URL", zeroClawURL, true); err != nil {
		return nil, err
	}

	optionalMinLen := func(key string, min int) (string, error) {
		v := getenv(key)
		if v == "" {
			return "", nil
		}
		if len(v) < min {
			return "", fmt.Errorf("%s must be at least %d characters", key, min)
		}
		return v, nil
	}
	migKey, err := optionalMinLen("MIGRATION_KEY", 16)
	if err != nil {
		return nil, err
	}
	extKey, err := optionalMinLen("EXTRACTION_KEY", 16)
	if err != nil {
		return nil, err
	}
	botKey, err := optionalMinLen("BOT_MANAGER_KEY", 16)
	if err != nil {
		return nil, err
	}
	botEncKey, err := optionalMinLen("BOT_MANAGER_ENCRYPTION_KEY", 32)
	if err != nil {
		return nil, err
	}
	botSyncTok, err := optionalMinLen("BOT_MANAGER_SYNC_TOKEN", 16)
	if err != nil {
		return nil, err
	}
	zcReloadTok, err := optionalMinLen("ZEROCLAW_MORNEVEN_RELOAD_TOKEN", 16)
	if err != nil {
		return nil, err
	}

	rawOrigins := str("CORS_ORIGIN", "http://localhost:3000")
	origins := make([]string, 0, 4)
	for _, o := range strings.Split(rawOrigins, ",") {
		if t := strings.TrimSpace(o); t != "" {
			origins = append(origins, t)
		}
	}

	return &Config{
		WorldPulseURL:       pulseURL,
		WorldPulseKey:       str("WORLDPULSE_READ_KEY", ""),
		WorldPulseAdminKey:  str("WORLDPULSE_ADMIN_KEY", ""),
		WorldPulseSync:      boolVal("WORLDPULSE_SYNC_ENABLED", true),
		Port:                port,
		Host:                str("HOST", "::"),
		NodeEnv:             nodeEnv,
		DatabaseURL:         dbURL,
		PrismaConnLimit:     prismaLimit,
		JWTAccessSecret:     jwtAccess,
		JWTRefreshSecret:    jwtRefresh,
		CORSOrigins:         origins,
		RateLimitWindowMs:   rateWin,
		RateLimitMax:        rateMax,
		MigrationRateWinMs:  migWin,
		MigrationRateMax:    migMax,
		AuthRateWinMs:       authWin,
		AuthRateMax:         authMax,
		SecurityLevel:       secLevel,
		SecurityBlockTTLMs:  blockTTL,
		SecurityRetainDays:  retainDays,
		SecurityHashPepper:  pepper,
		TrustCloudflare:     boolVal("TRUST_CLOUDFLARE_PROXY", isProd),
		TrustProxyHops:      trustHops,
		TurnstileSecretKey:  str("TURNSTILE_SECRET_KEY", ""),
		SecAlertTgBotToken:  str("SECURITY_ALERT_TELEGRAM_BOT_TOKEN", ""),
		SecAlertTgChatID:    str("SECURITY_ALERT_TELEGRAM_CHAT_ID", ""),
		SecAlertTgTopicID:   str("SECURITY_ALERT_TELEGRAM_TOPIC_ID", ""),
		SecAlertCooldownMs:  alertCooldown,
		OpsIngestURL:        opsURL,
		OpsIngestSecret:     str("MORNEVEN_OPS_INGEST_SECRET", ""),
		ExposeVersionPublic: boolVal("EXPOSE_VERSION_PUBLIC", !isProd),
		MaxDailyUploadCount: maxDailyCount,
		MaxDailyUploadMB:    maxDailyMB,
		MaxConcurrentUpload: maxUploads,
		MaxConcurrentBcrypt: maxBcrypt,
		WSMaxConnPerIP:      wsPerIP,
		WSMaxConnTotal:      wsTotal,
		FileScanProvider:    fileScan,
		AuthCookieEnabled:   boolVal("AUTH_COOKIE_ENABLED", false),
		AuthCookieDomain:    getenv("AUTH_COOKIE_DOMAIN"),
		MaxUploadMB:         maxUploadMB,
		StorageDriver:       storageDriver,
		LocalStoragePath:    str("LOCAL_STORAGE_PATH", "storage"),
		LocalStorageBase:    str("LOCAL_STORAGE_BASE_PATH", "/storage"),
		GCSBucketName:       getenv("GCS_BUCKET_NAME"),
		GCSProjectID:        getenv("GCS_PROJECT_ID"),
		S3BucketName:        getenv("S3_BUCKET_NAME"),
		S3Region:            getenv("S3_REGION"),
		S3Endpoint:          s3Endpoint,
		S3AccessKeyID:       getenv("S3_ACCESS_KEY_ID"),
		S3SecretAccessKey:   getenv("S3_SECRET_ACCESS_KEY"),
		S3ForcePathStyle:    boolVal("S3_FORCE_PATH_STYLE", false),
		ArchiveS3Bucket:     getenv("ARCHIVE_S3_BUCKET_NAME"),
		ArchiveS3Region:     getenv("ARCHIVE_S3_REGION"),
		ArchiveS3Endpoint:   archiveS3Endpoint,
		ArchiveS3AccessKey:  getenv("ARCHIVE_S3_ACCESS_KEY_ID"),
		ArchiveS3SecretKey:  getenv("ARCHIVE_S3_SECRET_ACCESS_KEY"),
		ArchiveS3PathStyle:  boolVal("ARCHIVE_S3_FORCE_PATH_STYLE", false),
		GDriveRootURL:       str("GDRIVE_WORKSPACE_ROOT_URL", ""),
		GDriveRootID:        str("GDRIVE_WORKSPACE_ROOT_ID", ""),
		GDriveProjectsID:    str("GDRIVE_PROJECTS_FOLDER_ID", ""),
		GDriveSAJSON:        str("GDRIVE_SERVICE_ACCOUNT_JSON", ""),
		MigrationKey:        migKey,
		ExtractionKey:       extKey,
		BotManagerKey:       botKey,
		BotManagerEncKey:    botEncKey,
		BotManagerSyncToken: botSyncTok,
		LegacyBotRuntime:       boolVal("MORNEVEN_LEGACY_BOT_RUNTIME_ENABLED", true),
		ZeroClawBaseURL:        zeroClawURL,
		ZeroClawReloadToken:    zcReloadTok,
		ZeroClawInternalToken:  getenv("ZEROCLAW_INTERNAL_TOKEN"),
		ZeroClawInternalHeader: str("ZEROCLAW_INTERNAL_HEADER", "x-zeroclaw-token"),
		WardOrigin:             strings.TrimRight(str("WARD_ORIGIN", "https://ward.morneven.com"), "/"),
	}, nil
}
