package main

import (
	"context"
	"log/slog"
)

// GTK's bindings send every GLib log record to slog, including the info
// and debug chatter (Vulkan device probing, on every start) that GLib's
// own writer keeps quiet unless G_MESSAGES_DEBUG asks for it. quietGLib
// drops those records and passes everything else on.
type quietGLib struct {
	slog.Handler
	verbose bool // G_MESSAGES_DEBUG is set
}

func (q quietGLib) Handle(ctx context.Context, r slog.Record) error {
	if !q.verbose && glibChatter(r) {
		return nil
	}
	return q.Handler.Handle(ctx, r)
}

func (q quietGLib) WithAttrs(as []slog.Attr) slog.Handler {
	return quietGLib{q.Handler.WithAttrs(as), q.verbose}
}

func (q quietGLib) WithGroup(name string) slog.Handler {
	return quietGLib{q.Handler.WithGroup(name), q.verbose}
}

// glibChatter reports a GLib record at info or debug level: GLib tags
// each record with its syslog priority, 6 for info and 7 for debug.
func glibChatter(r slog.Record) bool {
	chatter := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "priority" {
			v := a.Value.String()
			chatter = v == "6" || v == "7"
			return false
		}
		return true
	})
	return chatter
}
