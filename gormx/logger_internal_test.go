package gormx

import (
	"bytes"
	"context"
	"errors"
	"log"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/logger"
)

const loggerInternalSQL = `SELECT * FROM "credentials" WHERE credential_key = 'secret@example.com'`

func traceFailedQuery(l logger.Interface) {
	l.Trace(context.Background(), time.Now().Add(-time.Second), func() (string, int64) {
		return loggerInternalSQL, 0
	}, errors.New("boom"))
}

// baseLogger stands in for whatever the application installed as logger.Default.
func baseLogger(buf *bytes.Buffer, parameterized bool) logger.Interface {
	return logger.New(log.New(buf, "", 0), logger.Config{
		SlowThreshold:        200 * time.Millisecond,
		LogLevel:             logger.Warn,
		ParameterizedQueries: parameterized,
	})
}

func filterVars(t *testing.T, l logger.Interface) []interface{} {
	t.Helper()
	f, ok := l.(interface {
		ParamsFilter(context.Context, string, ...interface{}) (string, []interface{})
	})
	require.True(t, ok, "gorm only drops values for loggers that implement ParamsFilter")
	_, vars := f.ParamsFilter(context.Background(), "SELECT $1", "v")
	return vars
}

func TestNewLogger_SilentByDefault(t *testing.T) {
	var buf bytes.Buffer
	traceFailedQuery(newLogger(DefaultDatabaseConfig(), baseLogger(&buf, false)))
	assert.Empty(t, buf.String(), "slow and failed queries are not logged unless Debug is on")
}

// Debug logs every statement through the logger the application installed,
// not a separate one, so its output format and destination are kept.
func TestNewLogger_DebugLogsSQLThroughBase(t *testing.T) {
	var buf bytes.Buffer
	conf := DefaultDatabaseConfig()
	conf.Debug = true
	traceFailedQuery(newLogger(conf, baseLogger(&buf, false)))
	assert.Contains(t, buf.String(), "credential_key")
}

func TestNewLogger_ExcludeQueryVarsDropsValues(t *testing.T) {
	l := newLogger(DefaultDatabaseConfig(), baseLogger(&bytes.Buffer{}, false))
	assert.Empty(t, filterVars(t, l))
	// Raising the level later, as db.Debug() or db.Logger.LogMode(...) do, keeps dropping them.
	assert.Empty(t, filterVars(t, l.LogMode(logger.Info)))
}

// ExcludeQueryVars false does not add values back when the installed logger
// already leaves them out.
func TestNewLogger_ExcludeQueryVarsOffKeepsBaseChoice(t *testing.T) {
	conf := DefaultDatabaseConfig()
	conf.Tracing.ExcludeQueryVars = false
	assert.Empty(t, filterVars(t, newLogger(conf, baseLogger(&bytes.Buffer{}, true)).LogMode(logger.Info)))
	assert.Equal(t, []interface{}{"v"}, filterVars(t, newLogger(conf, baseLogger(&bytes.Buffer{}, false))))
}

func TestDefaultDatabaseConfig_ExcludesQueryAndVars(t *testing.T) {
	conf := DefaultDatabaseConfig()
	assert.True(t, conf.Tracing.ExcludeQuery)
	assert.True(t, conf.Tracing.ExcludeQueryVars)
}
