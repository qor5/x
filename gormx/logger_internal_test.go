package gormx

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

const loggerInternalSQL = `SELECT * FROM "credentials" WHERE credential_key = 'secret@example.com'`

func traceFailedQuery(l interface {
	Trace(context.Context, time.Time, func() (string, int64), error)
}) {
	l.Trace(context.Background(), time.Now().Add(-time.Second), func() (string, int64) {
		return loggerInternalSQL, 0
	}, errors.New("boom"))
}

func TestNewLogger_SilentByDefault(t *testing.T) {
	var buf bytes.Buffer
	traceFailedQuery(newLogger(DefaultDatabaseConfig(), &buf))
	assert.Empty(t, buf.String(), "slow and failed queries are not logged unless Debug is on")
}

func TestNewLogger_DebugLogsSQL(t *testing.T) {
	var buf bytes.Buffer
	conf := DefaultDatabaseConfig()
	conf.Debug = true
	traceFailedQuery(newLogger(conf, &buf))
	assert.Contains(t, buf.String(), "credential_key")
}

func TestNewLogger_ValuesFollowExcludeQueryVars(t *testing.T) {
	conf := DefaultDatabaseConfig()
	_, vars := newLogger(conf, &bytes.Buffer{}).(interface {
		ParamsFilter(context.Context, string, ...interface{}) (string, []interface{})
	}).ParamsFilter(context.Background(), "SELECT $1", "v")
	assert.Empty(t, vars, "default config drops values")

	conf.Tracing.ExcludeQueryVars = false
	_, vars = newLogger(conf, &bytes.Buffer{}).(interface {
		ParamsFilter(context.Context, string, ...interface{}) (string, []interface{})
	}).ParamsFilter(context.Background(), "SELECT $1", "v")
	assert.Equal(t, []interface{}{"v"}, vars)
}

func TestDefaultDatabaseConfig_ExcludesQueryAndVars(t *testing.T) {
	conf := DefaultDatabaseConfig()
	assert.True(t, conf.Tracing.ExcludeQuery)
	assert.True(t, conf.Tracing.ExcludeQueryVars)
}
