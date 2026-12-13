package gormx

import (
	"io"
	"log"
	"time"

	"gorm.io/gorm/logger"
)

// newLogger replaces gorm's logger.Default, which prints slow and failed queries
// with every value inline. It is silent unless conf.Debug is on; then it logs every
// statement. Values are left out while Tracing.ExcludeQueryVars is set, so the
// tracing settings also decide what reaches the logs.
func newLogger(conf *DatabaseConfig, w io.Writer) logger.Interface {
	level := logger.Silent
	if conf.Debug {
		level = logger.Info
	}
	return logger.New(log.New(w, "\r\n", log.LstdFlags), logger.Config{
		SlowThreshold:        200 * time.Millisecond,
		LogLevel:             level,
		Colorful:             true,
		ParameterizedQueries: conf.Tracing.ExcludeQueryVars,
	})
}
