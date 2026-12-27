package upload

func DefaultConfig() Config {
	return Config{MaxUploadBytes: 50 << 30, MinDurationMs: 1000}
}
