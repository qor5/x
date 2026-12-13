package gormx

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func TestNewLogger_DebugKeepsValues(t *testing.T) {
	f := newLogger(&DatabaseConfig{Debug: true}).(gorm.ParamsFilter)
	_, vars := f.ParamsFilter(context.Background(), "SELECT 1 WHERE a = $1", "v")
	assert.Equal(t, []any{"v"}, vars)
}
