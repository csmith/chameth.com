package syndications

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRecordKey(t *testing.T) {
	// Existing records are only replaced in place if their key is unchanged.
	date := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "3n3fvwr3k225d", recordKey(date, 105))
}
