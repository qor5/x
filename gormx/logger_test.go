package gormx_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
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
