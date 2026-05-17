//go:build !sqlcipher

package db

import (
	"database/sql"
	"errors"
)

// SQLCipherEnabled reports whether this build includes SQLCipher support.
const SQLCipherEnabled = false

// OpenSQLCipher returns an error because this build was compiled without
// the `sqlcipher` build tag. Use a build that includes SQLCipher, or set
// [storage] backend = "sqlite" in the config (or SKYCAP_STORAGE_BACKEND=sqlite).
func OpenSQLCipher(path, hexKey string) (*sql.DB, error) {
	return nil, errors.New(`this skycap build does not include SQLCipher support; set [storage] backend = "sqlite" (or SKYCAP_STORAGE_BACKEND=sqlite), or use a build with SQLCipher enabled`)
}
