package ffi

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestObservedComparison(t *testing.T) {
	name, err := ExactTable("HTTPServer")
	require.NoError(t, err)
	require.Equal(t, "http_server", name)
	for _, bad := range []string{"{", "\x00", `{"source":"entity","storage":{"tables":[]}}`} {
		_, err := DiffObserved(bad)
		require.Error(t, err)
	}
	diff, err := DiffObserved(`{"source":"entity Item { id:int primary, }","storage":{"tables":[]}}`)
	require.NoError(t, err)
	require.Contains(t, diff, "items")
}
