package gormx

import (
	"io"
	"log"
	"time"

	"gorm.io/gorm/logger"
)

// newLogger replaces gorm's logger.Default, which prints slow and failed queries
// with every value inline. It logs nothing unless conf.Debug turns on db.Debug(),
// and even then leaves values out while Tracing.ExcludeQueryVars is set, so the
// tracing settings also decide what reaches the logs.
func newLogger(conf *DatabaseConfig, w io.Writer) logger.Interface {
	return logger.New(log.New(w, "\r\n", log.LstdFlags), logger.Config{
		SlowThreshold:        200 * time.Millisecond,
		LogLevel:             logger.Silent,
		Colorful:             true,
		ParameterizedQueries: conf.Tracing.ExcludeQueryVars,
	})
}
