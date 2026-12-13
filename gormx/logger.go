package gormx

import (
	"log"
	"os"
	"time"

	"gorm.io/gorm/logger"
)

// newLogger is gorm's default logger (slow queries over 200ms and failed queries,
// to stdout) except that query values are left out unless Debug is on.
// Without it gorm falls back to logger.Default, which prints every value, so
// TracingConfig.ExcludeQuery/ExcludeQueryVars kept SQL values out of traces but not
// out of the logs. Values often hold personal data and credentials.
func newLogger(conf *DatabaseConfig) logger.Interface {
	return logger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), logger.Config{
		SlowThreshold:        200 * time.Millisecond,
		LogLevel:             logger.Warn,
		Colorful:             true,
		ParameterizedQueries: !conf.Debug,
	})
}
