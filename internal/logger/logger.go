// Package logger is the port of utils/logger.py on top of slog (stdout /
// stderr + OTLP, see internal/telemetry): Quiet only logs, Msg also sends the
// message to Discord / Slack (internal/notify) when DISCORD_TRIGGER or
// SLACK_TRIGGER is on and the level is at least LOG_LEVEL, exactly like
// log_msg did. The correlation id of the context is appended to the alert.
package logger

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"storage-bridge/internal/cid"
	"storage-bridge/internal/notify"
	"storage-bridge/internal/utils"
)

type hooks struct {
	discord, discordPublic, slack, slackPublic *notify.Discord
}

var (
	once sync.Once
	hk   hooks
)

func load() hooks {
	once.Do(func() {
		user := username()
		channel, emoji := utils.GetEnv("SLACK_CHANNEL", ""), utils.GetEnv("SLACK_EMOJI", "")
		hk = hooks{
			discord:       notify.NewDiscord(utils.GetEnv("DISCORD_TOKEN", ""), user),
			discordPublic: notify.NewDiscord(utils.GetEnv("DISCORD_TOKEN_PUBLIC", ""), user),
			slack:         notify.NewSlack(utils.GetEnv("SLACK_TOKEN", ""), user, channel, emoji),
			slackPublic:   notify.NewSlack(utils.GetEnv("SLACK_TOKEN_PUBLIC", ""), user, channel, emoji),
		}
	})
	return hk
}

func username() string {
	for _, k := range []string{"SLACK_USERNAME", "DISCORD_USERNAME"} {
		if u := utils.GetEnv(k, ""); utils.IsEnabled(u) {
			return u
		}
	}
	return "logger"
}

func isLevelPartOf(level string, levels ...string) bool {
	l := strings.ToLower(strings.TrimSpace(level))
	for _, v := range levels {
		if v == l {
			return true
		}
	}
	return false
}

func isDebug(level string) bool { return isLevelPartOf(level, "debug", "notice") }
func isWarn(level string) bool  { return isLevelPartOf(level, "warning", "warn") }
func isError(level string) bool { return isLevelPartOf(level, "error", "fatal", "crit") }

// ColorLevel is the attachment colour of a level (same as the Python version).
func ColorLevel(level string) string {
	switch {
	case isDebug(level):
		return "#D4D5D7"
	case isWarn(level):
		return "#FDCB94"
	case isError(level):
		return "#D80020"
	}
	return notify.InfoBlue
}

func emojiLevel(level string) string {
	switch {
	case isDebug(level):
		return ":mag:"
	case isWarn(level):
		return ":warning:"
	case isError(level):
		return ":fire:"
	}
	return ":floppy_disk:"
}

func intValueLevel(level string) int {
	switch {
	case isDebug(level):
		return 0
	case isWarn(level):
		return 2
	case isError(level):
		return 3
	}
	return 1
}

func slogLevel(level string) slog.Level {
	switch {
	case isDebug(level):
		return slog.LevelDebug
	case isWarn(level):
		return slog.LevelWarn
	case isError(level):
		return slog.LevelError
	}
	return slog.LevelInfo
}

// Quiet logs the message without notifying anyone (quiet_log_msg).
func Quiet(ctx context.Context, level, message string, attrs ...any) {
	slog.Default().Log(ctx, slogLevel(level), message, attrs...)
}

// Msg logs and notifies (log_msg).
func Msg(ctx context.Context, level, message string, attrs ...any) {
	notifyMsg(ctx, level, message, false, attrs...)
}

// Public is Msg also sent to the public webhooks (*_TOKEN_PUBLIC).
func Public(ctx context.Context, level, message string, attrs ...any) {
	notifyMsg(ctx, level, message, true, attrs...)
}

// Notice is the Discord text of a message: "[LEVEL] :emoji: message (cid = …)".
func Notice(ctx context.Context, level, message string) string {
	text := fmt.Sprintf("[%s] %s %s", strings.ToUpper(level), emojiLevel(level), message)
	if id := cid.Get(ctx); id != "" {
		text += fmt.Sprintf(" (cid = %s)", id)
	}
	return text
}

func notifyMsg(ctx context.Context, level, message string, public bool, attrs ...any) {
	Quiet(ctx, level, message, attrs...)
	if intValueLevel(level) < intValueLevel(utils.GetEnv("LOG_LEVEL", "INFO")) || !isNotifEnabled() {
		return
	}
	h := load()
	text, color := Notice(ctx, level, message), ColorLevel(level)
	send := func(private, pub *notify.Discord) {
		targets := []*notify.Discord{private}
		if public && pub.Enabled() {
			targets = append(targets, pub)
		}
		for _, t := range targets {
			if t.Enabled() {
				// best-effort: a failure is already logged by the transport
				_ = t.SendColored(context.WithoutCancel(ctx), color, text)
			}
		}
	}
	send(h.slack, h.slackPublic)
	send(h.discord, h.discordPublic)
}

func isNotifEnabled() bool {
	return utils.IsTrue(utils.GetEnv("SLACK_TRIGGER", "")) || utils.IsTrue(utils.GetEnv("DISCORD_TRIGGER", ""))
}
