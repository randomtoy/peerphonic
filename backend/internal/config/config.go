package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/randomtoy/peerphonic/backend/internal/core/domain"
)

type Config struct {
	MetadataDriver        string `json:"metadata_driver"`
	Address               string `json:"address"`
	MusicDir              string `json:"music_dir"`
	Database              string `json:"database"`
	DatabaseURL           string `json:"database_url"`
	CredentialKeyPath     string `json:"credential_key_path"`
	CacheDir              string `json:"cache_dir"`
	CacheSizeBytes        int64  `json:"cache_size_bytes"`
	TorrentDir            string `json:"torrent_dir"`
	TorrentSeed           bool   `json:"torrent_seed"`
	TorrentPort           int    `json:"torrent_port"`
	TorrentPortForwarding bool   `json:"torrent_port_forwarding"`
	TorrentUploadLimit    int64  `json:"torrent_upload_limit_bytes_per_second"`
	TorrentDownloadLimit  int64  `json:"torrent_download_limit_bytes_per_second"`
	TorrentMaxDownloads   int    `json:"torrent_max_active_downloads"`
	Username              string `json:"username"`
	Password              string `json:"password"`
	Scan                  bool   `json:"scan_on_start"`
	ScanIntervalSeconds   int    `json:"scan_interval_seconds"`
	JackettEnabled        bool   `json:"jackett_enabled"`
	JackettURL            string `json:"jackett_url"`
	JackettTimeoutSeconds int    `json:"jackett_timeout_seconds"`
	JackettAPIKeyFile     string `json:"jackett_api_key_file"`
	JackettAPIKey         string `json:"-"`
	SlskdURL              string `json:"slskd_url"`
	SlskdAPIKey           string `json:"slskd_api_key"`
	SlskdTimeoutSeconds   int    `json:"slskd_timeout_seconds"`
	SlskdDownloadsDir     string `json:"slskd_downloads_dir"`
	SlskdIncompleteDir    string `json:"slskd_incomplete_dir"`
	SlskdMaxDownloads     int    `json:"slskd_max_active_downloads"`
	SlskdRetryAttempts    int    `json:"slskd_retry_attempts"`
	SlskdPrebufferBytes   int64  `json:"slskd_prebuffer_bytes"`
	SlskdPrebufferSeconds int    `json:"slskd_prebuffer_timeout_seconds"`
	FFmpegPath            string `json:"ffmpeg_path"`
	AuthFailureLimit      int    `json:"auth_failure_limit"`
	AuthFailureWindow     int    `json:"auth_failure_window_seconds"`
	AuthBlockSeconds      int    `json:"auth_block_seconds"`
}

func Defaults() Config {
	return Config{
		MetadataDriver:        "sqlite",
		Address:               ":8080",
		Database:              "peerphonic.db",
		CacheDir:              "cache",
		CacheSizeBytes:        10 << 30,
		TorrentDir:            "torrents",
		TorrentSeed:           true,
		TorrentPort:           42069,
		TorrentMaxDownloads:   3,
		Username:              "admin",
		Password:              "admin",
		Scan:                  true,
		ScanIntervalSeconds:   300,
		JackettURL:            "http://127.0.0.1:9117",
		JackettTimeoutSeconds: 15,
		SlskdTimeoutSeconds:   15,
		SlskdMaxDownloads:     2,
		SlskdRetryAttempts:    3,
		SlskdPrebufferBytes:   1 << 20,
		SlskdPrebufferSeconds: 15,
		FFmpegPath:            "ffmpeg",
		AuthFailureLimit:      10,
		AuthFailureWindow:     60,
		AuthBlockSeconds:      60,
	}
}

// Load applies configuration in increasing precedence: defaults, JSON file,
// PEERPHONIC_* environment variables, then command-line flags.
func Load(args []string, lookupEnv func(string) (string, bool)) (Config, error) {
	cfg := Defaults()
	configPath := findConfigPath(args)
	if configPath == "" {
		if value, ok := lookupEnv("PEERPHONIC_CONFIG"); ok {
			configPath = value
		}
	}
	if configPath != "" {
		if err := readFile(configPath, &cfg); err != nil {
			return Config{}, err
		}
	}
	if err := applyEnv(&cfg, lookupEnv); err != nil {
		return Config{}, err
	}

	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&configPath, "config", configPath, "path to JSON configuration")
	flags.StringVar(&cfg.MetadataDriver, "metadata-driver", cfg.MetadataDriver, "metadata storage driver (sqlite or postgres)")
	flags.StringVar(&cfg.Address, "address", cfg.Address, "HTTP listen address")
	flags.StringVar(&cfg.MusicDir, "music", cfg.MusicDir, "music library directory")
	flags.StringVar(&cfg.Database, "database", cfg.Database, "SQLite database path")
	flags.StringVar(&cfg.DatabaseURL, "database-url", cfg.DatabaseURL, "PostgreSQL connection URL")
	flags.StringVar(&cfg.CredentialKeyPath, "credential-key", cfg.CredentialKeyPath, "credential encryption key path")
	flags.StringVar(&cfg.CacheDir, "cache", cfg.CacheDir, "media cache directory")
	flags.Int64Var(&cfg.CacheSizeBytes, "cache-size", cfg.CacheSizeBytes, "maximum media cache size in bytes")
	flags.StringVar(&cfg.TorrentDir, "torrents", cfg.TorrentDir, "directory containing torrent metadata")
	flags.BoolVar(&cfg.TorrentSeed, "torrent-seed", cfg.TorrentSeed, "upload verified torrent pieces")
	flags.IntVar(&cfg.TorrentPort, "torrent-port", cfg.TorrentPort, "BitTorrent listen port (0 chooses a random port)")
	flags.BoolVar(&cfg.TorrentPortForwarding, "torrent-port-forwarding", cfg.TorrentPortForwarding, "enable UPnP/NAT-PMP torrent port forwarding")
	flags.Int64Var(&cfg.TorrentUploadLimit, "torrent-upload-limit", cfg.TorrentUploadLimit, "torrent upload limit in bytes per second (0 is unlimited)")
	flags.Int64Var(&cfg.TorrentDownloadLimit, "torrent-download-limit", cfg.TorrentDownloadLimit, "torrent download limit in bytes per second (0 is unlimited)")
	flags.IntVar(&cfg.TorrentMaxDownloads, "torrent-max-downloads", cfg.TorrentMaxDownloads, "maximum concurrent background torrent track downloads")
	flags.StringVar(&cfg.Username, "username", cfg.Username, "OpenSubsonic username")
	flags.StringVar(&cfg.Password, "password", cfg.Password, "OpenSubsonic password")
	flags.BoolVar(&cfg.Scan, "scan", cfg.Scan, "scan music directory on startup")
	flags.IntVar(&cfg.ScanIntervalSeconds, "scan-interval", cfg.ScanIntervalSeconds, "background library scan interval in seconds (0 disables it)")
	flags.BoolVar(&cfg.JackettEnabled, "jackett-enabled", cfg.JackettEnabled, "enable managed Jackett")
	flags.StringVar(&cfg.JackettURL, "jackett-url", cfg.JackettURL, "managed Jackett base URL")
	flags.IntVar(&cfg.JackettTimeoutSeconds, "jackett-timeout", cfg.JackettTimeoutSeconds, "managed Jackett timeout in seconds")
	flags.StringVar(&cfg.JackettAPIKeyFile, "jackett-api-key-file", cfg.JackettAPIKeyFile, "managed Jackett API key file")
	flags.StringVar(&cfg.SlskdURL, "slskd-url", cfg.SlskdURL, "slskd HTTP API base URL")
	flags.IntVar(&cfg.SlskdTimeoutSeconds, "slskd-timeout", cfg.SlskdTimeoutSeconds, "slskd API timeout in seconds")
	flags.StringVar(&cfg.SlskdDownloadsDir, "slskd-downloads", cfg.SlskdDownloadsDir, "shared slskd completed downloads directory")
	flags.StringVar(&cfg.SlskdIncompleteDir, "slskd-incomplete", cfg.SlskdIncompleteDir, "shared slskd incomplete downloads directory")
	flags.IntVar(&cfg.SlskdMaxDownloads, "slskd-max-downloads", cfg.SlskdMaxDownloads, "maximum concurrent Soulseek track downloads")
	flags.IntVar(&cfg.SlskdRetryAttempts, "slskd-retry-attempts", cfg.SlskdRetryAttempts, "attempts for temporary Soulseek enqueue failures")
	flags.Int64Var(&cfg.SlskdPrebufferBytes, "slskd-prebuffer-bytes", cfg.SlskdPrebufferBytes, "Soulseek bytes buffered before playback")
	flags.IntVar(&cfg.SlskdPrebufferSeconds, "slskd-prebuffer-timeout", cfg.SlskdPrebufferSeconds, "maximum Soulseek prebuffer wait in seconds")
	flags.StringVar(&cfg.FFmpegPath, "ffmpeg", cfg.FFmpegPath, "FFmpeg executable for OpenSubsonic transcoding (empty disables it)")
	flags.IntVar(&cfg.AuthFailureLimit, "auth-failure-limit", cfg.AuthFailureLimit, "failed authentications allowed per client and window")
	flags.IntVar(&cfg.AuthFailureWindow, "auth-failure-window", cfg.AuthFailureWindow, "authentication failure window in seconds")
	flags.IntVar(&cfg.AuthBlockSeconds, "auth-block-time", cfg.AuthBlockSeconds, "authentication block duration in seconds")
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}
	if flags.NArg() != 0 {
		return Config{}, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if cfg.MusicDir == "" {
		return Config{}, errors.New("music directory is required (use --music or PEERPHONIC_MUSIC_DIR)")
	}
	cfg.MetadataDriver = strings.ToLower(strings.TrimSpace(cfg.MetadataDriver))
	if cfg.MetadataDriver != "sqlite" && cfg.MetadataDriver != "postgres" {
		return Config{}, errors.New("metadata driver must be sqlite or postgres")
	}
	if cfg.MetadataDriver == "postgres" && strings.TrimSpace(cfg.DatabaseURL) == "" {
		return Config{}, errors.New("PostgreSQL metadata storage requires --database-url or PEERPHONIC_DATABASE_URL")
	}
	if cfg.CacheSizeBytes <= 0 {
		return Config{}, errors.New("media cache size must be positive")
	}
	if cfg.TorrentPort < 0 || cfg.TorrentPort > 65535 {
		return Config{}, errors.New("torrent port must be between 0 and 65535")
	}
	if cfg.TorrentUploadLimit < 0 || cfg.TorrentDownloadLimit < 0 {
		return Config{}, errors.New("torrent transfer limits must be non-negative")
	}
	if cfg.TorrentMaxDownloads <= 0 {
		return Config{}, errors.New("torrent maximum active downloads must be positive")
	}
	if cfg.ScanIntervalSeconds < 0 {
		return Config{}, errors.New("scan interval must be non-negative")
	}
	if cfg.JackettEnabled {
		if cfg.JackettTimeoutSeconds <= 0 || cfg.JackettTimeoutSeconds > 300 {
			return Config{}, errors.New("Jackett timeout must be between 1 and 300 seconds")
		}
		if (strings.TrimSpace(cfg.JackettAPIKey) == "") == (cfg.JackettAPIKeyFile == "") {
			return Config{}, errors.New("set exactly one of PEERPHONIC_JACKETT_API_KEY or a Jackett API key file")
		}
		if !domain.ValidDiscoveryURL(cfg.JackettURL) {
			return Config{}, errors.New("invalid managed Jackett URL")
		}
	}
	if cfg.SlskdTimeoutSeconds <= 0 {
		return Config{}, errors.New("slskd timeout must be positive")
	}
	if cfg.SlskdMaxDownloads <= 0 || cfg.SlskdRetryAttempts <= 0 {
		return Config{}, errors.New("slskd download concurrency and retry attempts must be positive")
	}
	if cfg.SlskdPrebufferBytes <= 0 || cfg.SlskdPrebufferSeconds <= 0 {
		return Config{}, errors.New("slskd prebuffer size and timeout must be positive")
	}
	if cfg.AuthFailureLimit <= 0 || cfg.AuthFailureWindow <= 0 || cfg.AuthBlockSeconds <= 0 {
		return Config{}, errors.New("authentication rate-limit values must be positive")
	}

	var err error
	cfg.MusicDir, err = filepath.Abs(cfg.MusicDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve music directory: %w", err)
	}
	cfg.Database, err = filepath.Abs(cfg.Database)
	if err != nil {
		return Config{}, fmt.Errorf("resolve database path: %w", err)
	}
	if cfg.CredentialKeyPath == "" {
		cfg.CredentialKeyPath = cfg.Database + ".auth.key"
	} else if cfg.CredentialKeyPath, err = filepath.Abs(cfg.CredentialKeyPath); err != nil {
		return Config{}, fmt.Errorf("resolve credential key path: %w", err)
	}
	cfg.CacheDir, err = filepath.Abs(cfg.CacheDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve cache directory: %w", err)
	}
	if cfg.SlskdDownloadsDir == "" {
		cfg.SlskdDownloadsDir = filepath.Join(cfg.CacheDir, "soulseek", "downloads")
	} else if cfg.SlskdDownloadsDir, err = filepath.Abs(cfg.SlskdDownloadsDir); err != nil {
		return Config{}, fmt.Errorf("resolve slskd downloads directory: %w", err)
	}
	if cfg.SlskdIncompleteDir == "" {
		cfg.SlskdIncompleteDir = filepath.Join(cfg.CacheDir, "soulseek", "incomplete")
	} else if cfg.SlskdIncompleteDir, err = filepath.Abs(cfg.SlskdIncompleteDir); err != nil {
		return Config{}, fmt.Errorf("resolve slskd incomplete directory: %w", err)
	}
	cfg.TorrentDir, err = filepath.Abs(cfg.TorrentDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve torrent metadata directory: %w", err)
	}
	return cfg, nil
}

func findConfigPath(args []string) string {
	for i, arg := range args {
		if strings.HasPrefix(arg, "--config=") {
			return strings.TrimPrefix(arg, "--config=")
		}
		if arg == "--config" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func readFile(path string, cfg *Config) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open config file: %w", err)
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(cfg); err != nil {
		return fmt.Errorf("decode config file: %w", err)
	}
	return nil
}

func applyEnv(cfg *Config, lookup func(string) (string, bool)) error {
	for key, target := range map[string]*string{
		"PEERPHONIC_METADATA_DRIVER":      &cfg.MetadataDriver,
		"PEERPHONIC_ADDRESS":              &cfg.Address,
		"PEERPHONIC_MUSIC_DIR":            &cfg.MusicDir,
		"PEERPHONIC_DATABASE":             &cfg.Database,
		"PEERPHONIC_DATABASE_URL":         &cfg.DatabaseURL,
		"PEERPHONIC_CREDENTIAL_KEY_PATH":  &cfg.CredentialKeyPath,
		"PEERPHONIC_CACHE_DIR":            &cfg.CacheDir,
		"PEERPHONIC_TORRENT_DIR":          &cfg.TorrentDir,
		"PEERPHONIC_USERNAME":             &cfg.Username,
		"PEERPHONIC_PASSWORD":             &cfg.Password,
		"PEERPHONIC_JACKETT_URL":          &cfg.JackettURL,
		"PEERPHONIC_JACKETT_API_KEY":      &cfg.JackettAPIKey,
		"PEERPHONIC_JACKETT_API_KEY_FILE": &cfg.JackettAPIKeyFile,
		"PEERPHONIC_SLSKD_URL":            &cfg.SlskdURL,
		"PEERPHONIC_SLSKD_API_KEY":        &cfg.SlskdAPIKey,
		"PEERPHONIC_SLSKD_DOWNLOADS_DIR":  &cfg.SlskdDownloadsDir,
		"PEERPHONIC_SLSKD_INCOMPLETE_DIR": &cfg.SlskdIncompleteDir,
		"PEERPHONIC_FFMPEG_PATH":          &cfg.FFmpegPath,
	} {
		if value, ok := lookup(key); ok {
			*target = value
		}
	}
	if value, ok := lookup("PEERPHONIC_JACKETT_ENABLED"); ok {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_JACKETT_ENABLED: %w", err)
		}
		cfg.JackettEnabled = parsed
	}
	if value, ok := lookup("PEERPHONIC_SCAN_ON_START"); ok {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_SCAN_ON_START: %w", err)
		}
		cfg.Scan = parsed
	}
	if value, ok := lookup("PEERPHONIC_SCAN_INTERVAL_SECONDS"); ok {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_SCAN_INTERVAL_SECONDS: %w", err)
		}
		cfg.ScanIntervalSeconds = parsed
	}
	if value, ok := lookup("PEERPHONIC_SLSKD_TIMEOUT_SECONDS"); ok {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_SLSKD_TIMEOUT_SECONDS: %w", err)
		}
		cfg.SlskdTimeoutSeconds = parsed
	}
	if value, ok := lookup("PEERPHONIC_TORRENT_SEED"); ok {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_TORRENT_SEED: %w", err)
		}
		cfg.TorrentSeed = parsed
	}
	if value, ok := lookup("PEERPHONIC_TORRENT_PORT_FORWARDING"); ok {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_TORRENT_PORT_FORWARDING: %w", err)
		}
		cfg.TorrentPortForwarding = parsed
	}
	if value, ok := lookup("PEERPHONIC_CACHE_SIZE_BYTES"); ok {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_CACHE_SIZE_BYTES: %w", err)
		}
		cfg.CacheSizeBytes = parsed
	}
	if value, ok := lookup("PEERPHONIC_SLSKD_PREBUFFER_BYTES"); ok {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_SLSKD_PREBUFFER_BYTES: %w", err)
		}
		cfg.SlskdPrebufferBytes = parsed
	}
	if value, ok := lookup("PEERPHONIC_TORRENT_PORT"); ok {
		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_TORRENT_PORT: %w", err)
		}
		cfg.TorrentPort = parsed
	}
	if value, ok := lookup("PEERPHONIC_TORRENT_UPLOAD_LIMIT_BYTES_PER_SECOND"); ok {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_TORRENT_UPLOAD_LIMIT_BYTES_PER_SECOND: %w", err)
		}
		cfg.TorrentUploadLimit = parsed
	}
	if value, ok := lookup("PEERPHONIC_TORRENT_DOWNLOAD_LIMIT_BYTES_PER_SECOND"); ok {
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return fmt.Errorf("parse PEERPHONIC_TORRENT_DOWNLOAD_LIMIT_BYTES_PER_SECOND: %w", err)
		}
		cfg.TorrentDownloadLimit = parsed
	}
	for key, target := range map[string]*int{
		"PEERPHONIC_JACKETT_TIMEOUT_SECONDS":         &cfg.JackettTimeoutSeconds,
		"PEERPHONIC_TORRENT_MAX_ACTIVE_DOWNLOADS":    &cfg.TorrentMaxDownloads,
		"PEERPHONIC_SLSKD_MAX_ACTIVE_DOWNLOADS":      &cfg.SlskdMaxDownloads,
		"PEERPHONIC_SLSKD_RETRY_ATTEMPTS":            &cfg.SlskdRetryAttempts,
		"PEERPHONIC_SLSKD_PREBUFFER_TIMEOUT_SECONDS": &cfg.SlskdPrebufferSeconds,
		"PEERPHONIC_AUTH_FAILURE_LIMIT":              &cfg.AuthFailureLimit,
		"PEERPHONIC_AUTH_FAILURE_WINDOW_SECONDS":     &cfg.AuthFailureWindow,
		"PEERPHONIC_AUTH_BLOCK_SECONDS":              &cfg.AuthBlockSeconds,
	} {
		if value, ok := lookup(key); ok {
			parsed, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("parse %s: %w", key, err)
			}
			*target = parsed
		}
	}
	return nil
}

// JackettKey reads the mounted secret on demand so key rotation and a
// temporarily missing file do not require restarting the media server.
func (cfg Config) JackettKey() (string, error) {
	if !cfg.JackettEnabled {
		return "", errors.New("managed Jackett is disabled")
	}
	key := cfg.JackettAPIKey
	if cfg.JackettAPIKeyFile != "" {
		data, err := os.ReadFile(cfg.JackettAPIKeyFile)
		if err != nil {
			return "", errors.New("managed Jackett API key file unavailable")
		}
		key = string(data)
	}
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, "\r\n") {
		return "", errors.New("invalid managed Jackett API key")
	}
	return key, nil
}
