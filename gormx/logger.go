package gormx

import (
	"context"

	"gorm.io/gorm/logger"
)

// newLogger derives the gorm logger from base, the logger.Default the
// application left in place or installed (gorm's own one prints slow and failed
// queries with every value inline). It is silent unless conf.Debug is on; then
// it logs every statement through base. While Tracing.ExcludeQueryVars is set,
// values are left out whatever base would do; otherwise base decides. gorm's
// Scan logs through its own recorder, which skips ParamsFilter, so its values
// still show once the level is Info or a Scan fails at Warn.
func newLogger(conf *DatabaseConfig, base logger.Interface) logger.Interface {
	level := logger.Silent
	if conf.Debug {
		level = logger.Info
	}
	l := base.LogMode(level)
	if conf.Tracing.ExcludeQueryVars {
		l = noValuesLogger{l}
	}
	return l
}

// noValuesLogger makes gorm leave bound values out of the SQL it hands to the
// logger, and keeps doing so when the level is changed later.
type noValuesLogger struct{ logger.Interface }

func (l noValuesLogger) LogMode(level logger.LogLevel) logger.Interface {
	return noValuesLogger{l.Interface.LogMode(level)}
}

func (noValuesLogger) ParamsFilter(_ context.Context, sql string, _ ...interface{}) (string, []interface{}) {
	return sql, nil
}
