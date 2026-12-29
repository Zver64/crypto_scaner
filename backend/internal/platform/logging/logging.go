package logging

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"strings"
)

const redacted = "[REDACTED]"

// Urgent marks an error record that the administrator must get at its first
// occurrence, without waiting for it to recur (opsnotify).
var Urgent = slog.Bool("urgent", true)

// Options are the optional logger settings.
type Options struct {
	// Forward receives a copy of every redacted record at error level, with the attributes added through With, whatever the configured
	// level. It must not block.
	Forward func(slog.Record)
}

// New constructs the process logger. Values supplied as secrets are removed
// from messages and attributes in addition to key-based redaction.
func New(output io.Writer, configuredLevel string, options Options, secrets ...string) *slog.Logger {
	jsonHandler := slog.NewJSONHandler(output, &slog.HandlerOptions{Level: parseLevel(configuredLevel)})
	return slog.New(&safeHandler{next: jsonHandler, secrets: nonEmpty(secrets), forward: options.Forward})
}

type safeHandler struct {
	next    slog.Handler
	secrets []string
	forward func(slog.Record)
	// attrs are the redacted attributes added through WithAttrs, kept for
	// forwarded records.
	attrs []slog.Attr
}

// Enabled reports levels the output writes and, with forwarding, every
// error, because the configured level limits only the output.
func (h *safeHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.forwards(level) || h.next.Enabled(ctx, level)
}

func (h *safeHandler) forwards(level slog.Level) bool {
	return h.forward != nil && level >= slog.LevelError
}

func (h *safeHandler) Handle(ctx context.Context, record slog.Record) error {
	safeRecord := slog.NewRecord(record.Time, record.Level, h.clean(record.Message), record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		safeRecord.AddAttrs(h.cleanAttr(attr))
		return true
	})
	if h.forwards(record.Level) {
		forwarded := safeRecord.Clone()
		forwarded.AddAttrs(h.attrs...)
		h.forward(forwarded)
	}
	if !h.next.Enabled(ctx, record.Level) {
		return nil
	}
	return h.next.Handle(ctx, safeRecord)
}

func (h *safeHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	safe := make([]slog.Attr, 0, len(attrs))
	for _, attr := range attrs {
		safe = append(safe, h.cleanAttr(attr))
	}
	return &safeHandler{next: h.next.WithAttrs(safe), secrets: h.secrets, forward: h.forward, attrs: append(slices.Clip(h.attrs), safe...)}
}

func (h *safeHandler) WithGroup(name string) slog.Handler {
	return &safeHandler{next: h.next.WithGroup(name), secrets: h.secrets, forward: h.forward, attrs: h.attrs}
}

func (h *safeHandler) cleanAttr(attr slog.Attr) slog.Attr {
	if sensitiveKey(attr.Key) {
		return slog.String(attr.Key, redacted)
	}

	value := attr.Value.Resolve()
	switch value.Kind() {
	case slog.KindString:
		attr.Value = slog.StringValue(h.clean(value.String()))
	case slog.KindAny:
		if err, ok := value.Any().(error); ok {
			attr.Value = slog.StringValue(h.clean(err.Error()))
			break
		}
		// JSON handlers recursively serialize arbitrary values, bypassing the
		// attribute-level sanitizer. Treat opaque values as sensitive because
		// their nested shape and String methods are not under logger control.
		attr.Value = slog.StringValue(redacted)
	case slog.KindGroup:
		group := value.Group()
		cleaned := make([]slog.Attr, 0, len(group))
		for _, child := range group {
			cleaned = append(cleaned, h.cleanAttr(child))
		}
		attr.Value = slog.GroupValue(cleaned...)
	}
	return attr
}

func (h *safeHandler) clean(value string) string {
	for _, secret := range h.secrets {
		value = strings.ReplaceAll(value, secret, redacted)
	}
	return value
}

func parseLevel(value string) slog.Level {
	switch value {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func sensitiveKey(key string) bool {
	normalized := strings.Map(func(character rune) rune {
		switch {
		case character >= 'a' && character <= 'z':
			return character
		case character >= 'A' && character <= 'Z':
			return character + ('a' - 'A')
		case character >= '0' && character <= '9':
			return character
		default:
			return -1
		}
	}, key)
	return strings.Contains(normalized, "secret") ||
		strings.Contains(normalized, "token") ||
		strings.Contains(normalized, "authorization") ||
		strings.Contains(normalized, "databaseurl") ||
		strings.Contains(normalized, "initdata") ||
		normalized == "update" ||
		strings.Contains(normalized, "telegramupdate")
}

func nonEmpty(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" {
			result = append(result, value)
		}
	}
	return result
}
