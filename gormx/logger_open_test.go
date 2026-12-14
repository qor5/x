//go:build unix

package gormx_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
	gormlogger "gorm.io/gorm/logger"

	"github.com/qor5/x/v3/gormx"
)

const secretValue = "secret@example.com"

// captureStdout returns what is written to file descriptor 1 while fn runs.
// gorm's own logger.Default holds os.Stdout from package init, so swapping the
// os.Stdout variable would not reach it; the descriptor itself is redirected.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	saved, err := unix.Dup(1)
	require.NoError(t, err)
	require.NoError(t, unix.Dup2(int(w.Fd()), 1))
	done := make(chan []byte)
	go func() {
		b, _ := io.ReadAll(r)
		done <- b
	}()
	func() {
		defer func() {
			_ = os.Stdout.Sync()
			_ = unix.Dup2(saved, 1)
			_ = unix.Close(saved)
			_ = w.Close()
		}()
		fn()
	}()
	return string(<-done)
}

// openAndQuery opens a connection through gormx.Open, then runs one query that
// succeeds and one that fails, each carrying secretValue as a bound value. The
// markers are SQL comments, so only a log of the SQL itself contains them, not
// the database's error message or the tracing plugin's span log.
func openAndQuery(t *testing.T, conf *gormx.DatabaseConfig, raise bool) {
	t.Helper()
	conf.DSN = suite.DSN()
	db, closer, err := gormx.Open(context.Background(), conf)
	require.NoError(t, err)
	defer func() { _ = closer.Close() }()
	if raise {
		// What callers do to turn on SQL logging after Open.
		db.Logger = db.Logger.LogMode(gormlogger.Info)
	}
	// Row, not Scan: gorm's Scan logs through its own recorder and ignores ParamsFilter.
	var n int
	require.NoError(t, db.Raw("SELECT length(?) /* ok-marker */", secretValue).Row().Scan(&n))
	// Exec, so gorm sees the error and logs it as a failed query.
	require.Error(t, db.Exec("SELECT 1/0 /* failed-marker */ WHERE ? <> ''", secretValue).Error)
}

type openLogCase struct {
	name         string
	debug        bool
	excludeVars  bool
	raise        bool
	expectSQL    bool
	expectValues bool
}

func runOpenLogCase(t *testing.T, c openLogCase, out func(fn func()) string) {
	t.Run(c.name, func(t *testing.T) {
		conf := gormx.DefaultDatabaseConfig()
		conf.Debug = c.debug
		conf.Tracing.ExcludeQueryVars = c.excludeVars
		got := out(func() { openAndQuery(t, conf, c.raise) })
		if c.expectSQL {
			assert.Contains(t, got, "ok-marker")
			assert.Contains(t, got, "failed-marker")
		} else {
			assert.NotContains(t, got, "ok-marker")
			assert.NotContains(t, got, "failed-marker")
		}
		if c.expectValues {
			assert.Contains(t, got, secretValue)
		} else {
			assert.NotContains(t, got, secretValue)
		}
	})
}

// With gorm's own logger.Default left in place, gormx logs to stdout, as gorm did.
func TestOpen_LogsWithGormDefault(t *testing.T) {
	stdout := func(fn func()) string { return captureStdout(t, fn) }
	for _, c := range []openLogCase{
		{name: "default config: nothing, not even the failed query", excludeVars: true},
		{name: "Debug: every statement, no values", debug: true, excludeVars: true, expectSQL: true},
		{name: "level raised after Open: every statement, no values", excludeVars: true, raise: true, expectSQL: true},
		{name: "Debug with ExcludeQueryVars off: values inline", debug: true, expectSQL: true, expectValues: true},
	} {
		runOpenLogCase(t, c, stdout)
	}
}

// An application that installs its own logger.Default (here JSON through slog,
// leaving values out) keeps it: gormx logs through it and only sets the level.
func TestOpen_LogsWithInstalledDefault(t *testing.T) {
	var buf bytes.Buffer
	orig := gormlogger.Default
	gormlogger.Default = gormlogger.NewSlogLogger(slog.New(slog.NewJSONHandler(&buf, nil)), gormlogger.Config{
		LogLevel:             gormlogger.Warn,
		ParameterizedQueries: true,
	})
	t.Cleanup(func() { gormlogger.Default = orig })

	installed := func(fn func()) string {
		buf.Reset()
		stdout := captureStdout(t, fn)
		assert.NotContains(t, stdout, "ok-marker", "nothing goes to stdout behind the installed logger")
		return buf.String()
	}
	for _, c := range []openLogCase{
		{name: "default config: nothing", excludeVars: true},
		{name: "Debug: every statement, no values", debug: true, excludeVars: true, expectSQL: true},
		{name: "ExcludeQueryVars off: the installed logger still leaves values out", debug: true, expectSQL: true},
		{name: "level raised after Open, ExcludeQueryVars off: no values", raise: true, expectSQL: true},
	} {
		runOpenLogCase(t, c, installed)
	}
}
