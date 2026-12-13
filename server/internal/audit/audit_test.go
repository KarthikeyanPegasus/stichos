package audit

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

type captureExecer struct {
	args []any
}

func (c *captureExecer) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	c.args = args
	return pgconn.CommandTag{}, nil
}

func TestRecordSendsJSONAsText(t *testing.T) {
	db := &captureExecer{}
	err := Record(context.Background(), db, Entry{
		Before:   map[string]string{"status": "old"},
		After:    map[string]string{"status": "new"},
		Metadata: map[string]any{"channel": "google"},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, index := range []int{5, 6, 10} {
		value, ok := db.args[index].(string)
		if !ok {
			t.Fatalf("argument %d has type %T, want string", index, db.args[index])
		}
		if !json.Valid([]byte(value)) {
			t.Errorf("argument %d is not valid JSON: %q", index, value)
		}
	}
}
