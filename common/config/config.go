package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

type ConfigReader struct {
	Errs []error
}

func (r *ConfigReader) Fail(format string, args ...any) {
	r.Errs = append(r.Errs, fmt.Errorf(format, args...))
}

func (r *ConfigReader) Required(key string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		r.Fail("%s is required", key)
	}
	return v
}

func (r *ConfigReader) Str(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func (r *ConfigReader) Int32(key string, def int32) int32 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 0 {
		r.Fail("%s: invalid non-negative integer %q", key, v)
		return def
	}
	return int32(n)
}

func (r *ConfigReader) Duration(key string, def time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		r.Fail("%s: invalid positive duration %q (example: 5s)", key, v)
		return def
	}
	return d
}

func (r *ConfigReader) List(key string) []string {
	var out []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		r.Fail("%s is required (comma-separated host:port list)", key)
	}
	return out
}

func (r *ConfigReader) LogLevel(key string, def slog.Level) slog.Level {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(v)); err != nil {
		r.Fail("%s: invalid level %q (debug|info|warn|error)", key, v)
		return def
	}
	return l
}
