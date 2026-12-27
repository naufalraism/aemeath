package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"gorm.io/gorm/logger"
	"gorm.io/gorm/utils"

	"github.com/naufalraism/aemeath"
)

// slowStatement is the time from which a statement is logged as slow.
const slowStatement = 200 * time.Millisecond

// sqlLog is GORM's logger unless the app sets one: failed and slow
// statements, as records of the app's logger (slog.Default() until the plugin
// is registered). A missing row is a normal 404 and is not logged. The SQL is
// logged with placeholders and without its values, which hold e-mail
// addresses, password hashes and tokens; so is the text of the error (see
// withoutValues).
type sqlLog struct {
	level logger.LogLevel
	app   *atomic.Pointer[aemeath.App] // set by Apply; shared by the copies LogMode makes
}

func newSQLLog() *sqlLog { return &sqlLog{logger.Warn, new(atomic.Pointer[aemeath.App])} }

// log is the app's logger, or slog.Default() for no app.
func (l *sqlLog) log() *slog.Logger { return l.app.Load().Logger() }

// LogMode returns a logger with another level (DB.Debug asks for Info).
func (l *sqlLog) LogMode(level logger.LogLevel) logger.Interface { return &sqlLog{level, l.app} }

// ParamsFilter keeps the values out of the SQL that Trace gets.
func (l *sqlLog) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}

func (l *sqlLog) message(ctx context.Context, needs logger.LogLevel, level slog.Level, source, format string, args []any) {
	if l.level >= needs {
		l.log().Log(ctx, level, "aemeath/db: "+fmt.Sprintf(format, args...), "source", source)
	}
}

// Info, Warn and Error log GORM's own messages.
func (l *sqlLog) Info(ctx context.Context, format string, args ...any) {
	l.message(ctx, logger.Info, slog.LevelInfo, utils.FileWithLineNum(), format, args)
}

// Warn is described at Info.
func (l *sqlLog) Warn(ctx context.Context, format string, args ...any) {
	l.message(ctx, logger.Warn, slog.LevelWarn, utils.FileWithLineNum(), format, args)
}

// Error is described at Info.
func (l *sqlLog) Error(ctx context.Context, format string, args ...any) {
	l.message(ctx, logger.Error, slog.LevelError, utils.FileWithLineNum(), format, args)
}

// Trace logs one statement.
func (l *sqlLog) Trace(ctx context.Context, begin time.Time, statement func() (string, int64), err error) {
	took := time.Since(begin)
	var level slog.Level
	var msg string
	switch {
	case err != nil && l.level >= logger.Error && !errors.Is(err, logger.ErrRecordNotFound):
		level, msg = slog.LevelError, "aemeath/db: a statement failed"
	case took > slowStatement && l.level >= logger.Warn:
		level, msg = slog.LevelWarn, "aemeath/db: a statement was slow"
	case l.level >= logger.Info:
		level, msg = slog.LevelInfo, "aemeath/db: statement"
	default:
		return
	}
	sql, rows := statement()
	attrs := []any{"sql", sql, "duration_ms", float64(took.Microseconds()) / 1000}
	if rows >= 0 {
		attrs = append(attrs, "rows", rows)
	}
	if err != nil {
		attrs = append(attrs, "error", withoutValues(err.Error(), sql))
	}
	l.log().Log(ctx, level, msg, append(attrs, "source", utils.FileWithLineNum())...)
}
