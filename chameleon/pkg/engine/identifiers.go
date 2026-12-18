package engine

import "github.com/chameleon-db/chameleondb/chameleon/internal/ffi"

// QuoteIdent renders one physical identifier using the core's PostgreSQL rules.
func QuoteIdent(name string) (string, error) { return ffi.QuoteIdent(name) }
