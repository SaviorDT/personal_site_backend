package database

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm/logger"
	"gorm.io/gorm/utils"

	"personal_site/logging"
)

const slowQueryThreshold = 200 * time.Millisecond

// queryLogger reports slow queries only. Query errors are returned to the
// caller, who logs them with the request they belong to.
type queryLogger struct{}

func (l queryLogger) LogMode(logger.LogLevel) logger.Interface { return l }

func (queryLogger) Info(context.Context, string, ...any) {}

func (queryLogger) Warn(ctx context.Context, format string, args ...any) {
	slog.WarnContext(ctx, "gorm: "+logging.RedactText(fmt.Sprintf(format, args...)))
}

func (queryLogger) Error(ctx context.Context, format string, args ...any) {
	slog.WarnContext(ctx, "gorm: "+logging.RedactText(fmt.Sprintf(format, args...)))
}

func (queryLogger) Trace(ctx context.Context, begin time.Time, fc func() (sql string, rowsAffected int64), _ error) {
	elapsed := time.Since(begin)
	if elapsed < slowQueryThreshold {
		return
	}
	sql, rows := fc()
	slog.WarnContext(ctx, "slow query",
		"sql", sql, "rows", rows, "duration_ms", elapsed.Milliseconds(), "caller", utils.FileWithLineNum())
}

// ParamsFilter keeps bound values, which are user data, out of the logged SQL.
func (queryLogger) ParamsFilter(_ context.Context, sql string, _ ...any) (string, []any) {
	return sql, nil
}

// driverLogger receives what the MySQL driver would print to stderr by itself.
type driverLogger struct{}

func (driverLogger) Print(args ...any) {
	slog.Warn("mysql driver: " + logging.RedactText(fmt.Sprint(args...)))
}
