package db

// MySQL reports whether the live engine speaks MySQL.
//
// The answer must come from the engine, not from config.Instance.DbType: a test
// can open a MySQL engine while the configuration still says sqlite, and a
// config file edited under a running server disagrees until the next restart.
// Quoting rules depend on the real dialect, so this asks the driver.
func MySQL() bool {
	if Instance == nil {
		return false
	}
	dialect := Instance.Dialect()
	if dialect == nil || dialect.URI() == nil {
		return false
	}
	return dialect.URI().DBType == "mysql"
}
