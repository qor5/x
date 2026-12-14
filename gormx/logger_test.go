package gormx_test

import (
	"bytes"
	"context"
	"log"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/qor5/x/v3/gormx"
)

const loggerTestSQL = `SELECT * FROM "credentials" WHERE credential_key = $1`

func paramsFilter(t *testing.T, db *gorm.DB) gorm.ParamsFilter {
	t.Helper()
	f, ok := db.Logger.(gorm.ParamsFilter)
	require.True(t, ok, "gorm only drops values for loggers that implement ParamsFilter")
	return f
}

func TestOpen_LoggerDropsQueryValues(t *testing.T) {
	f := paramsFilter(t, suite.DB())
	sql, vars := f.ParamsFilter(context.Background(), loggerTestSQL, "secret@example.com")
	assert.Equal(t, loggerTestSQL, sql)
	assert.Empty(t, vars)

	// Debug() raises the log level on the same logger; values must still be dropped.
	f = paramsFilter(t, suite.DB().Debug())
	_, vars = f.ParamsFilter(context.Background(), loggerTestSQL, "secret@example.com")
	assert.Empty(t, vars)
}

// An application that installs its own logger.Default (say, one writing JSON
// through slog with values left out) keeps it: Open logs through it and does
// not put values back even when ExcludeQueryVars is off.
func TestOpen_LogsThroughInstalledDefault(t *testing.T) {
	var buf bytes.Buffer
	orig := gormlogger.Default
	gormlogger.Default = gormlogger.New(log.New(&buf, "", 0), gormlogger.Config{
		LogLevel:             gormlogger.Warn,
		ParameterizedQueries: true,
	})
	t.Cleanup(func() { gormlogger.Default = orig })

	conf := gormx.DefaultDatabaseConfig()
	conf.DSN = suite.DSN()
	conf.Tracing.ExcludeQueryVars = false
	db, closer, err := gormx.Open(context.Background(), conf)
	require.NoError(t, err)
	t.Cleanup(func() { _ = closer.Close() })

	db.Logger = db.Logger.LogMode(gormlogger.Info)
	var n int
	// Row, not Scan: gorm's Scan logs through its own recorder and ignores ParamsFilter.
	require.NoError(t, db.Raw("SELECT length(?)", "secret@example.com").Row().Scan(&n))
	assert.Contains(t, buf.String(), "SELECT length(")
	assert.NotContains(t, buf.String(), "secret@example.com")
}
