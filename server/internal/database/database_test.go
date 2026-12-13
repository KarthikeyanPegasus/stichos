package database

import "testing"

func TestIntEnvBoundsConnectionPoolValues(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int32
	}{
		{name: "valid", value: "64", want: 64},
		{name: "over limit", value: "10001", want: 30},
		{name: "int32 overflow", value: "2147483648", want: 30},
		{name: "invalid", value: "nope", want: 30},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TEST_DB_POOL_LIMIT", tt.value)
			if got := intEnv("TEST_DB_POOL_LIMIT", 30); got != tt.want {
				t.Fatalf("intEnv() = %d, want %d", got, tt.want)
			}
		})
	}
}
