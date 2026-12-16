package remote

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"
)

func queryMySQLHealth(ctx context.Context, inst DBInstance) (bool, map[string]any) {
	pass := os.Getenv(inst.PasswordEnv)
	if pass == "" {
		return false, map[string]any{"error": fmt.Sprintf("variavel de ambiente %s nao definida", inst.PasswordEnv)}
	}
	cfg := mysql.NewConfig()
	cfg.User = inst.Username
	cfg.Passwd = pass
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("%s:%d", inst.Host, inst.Port)
	cfg.DBName = inst.Database
	cfg.Timeout = 5 * time.Second
	cfg.ReadTimeout = 5 * time.Second
	cfg.Params = map[string]string{"transaction_read_only": "1"}
	switch inst.SSLMode {
	case "disable", "false":
		cfg.TLSConfig = "false"
	case "preferred":
		cfg.TLSConfig = "preferred"
	default:
		cfg.TLSConfig = "skip-verify"
	}

	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return false, map[string]any{"error": "falha ao inicializar cliente MySQL"}
	}
	defer db.Close()

	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(qctx); err != nil {
		return false, map[string]any{"error": "falha ao conectar no MySQL"}
	}

	status := map[string]int64{}
	rows, err := db.QueryContext(qctx, `SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected','Threads_running','Innodb_row_lock_current_waits','Innodb_row_lock_waits')`)
	if err != nil {
		return false, map[string]any{"error": "falha ao consultar SHOW GLOBAL STATUS"}
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) == nil {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				status[k] = n
			}
		}
	}

	var maxConn int64
	var varName, varVal string
	if db.QueryRowContext(qctx, `SHOW VARIABLES LIKE 'max_connections'`).Scan(&varName, &varVal) == nil {
		maxConn, _ = strconv.ParseInt(varVal, 10, 64)
	}

	var slowQueries int
	var maxQuerySec int
	_ = db.QueryRowContext(qctx, `SELECT count(*), coalesce(max(TIME), 0) FROM information_schema.processlist WHERE COMMAND <> 'Sleep' AND TIME > 5`).Scan(&slowQueries, &maxQuerySec)

	return true, map[string]any{
		"instance":              inst.Name,
		"engine":                "mysql",
		"database":              inst.Database,
		"max_connections":       maxConn,
		"threads_connected":     status["Threads_connected"],
		"threads_running":       status["Threads_running"],
		"innodb_lock_waits_now": status["Innodb_row_lock_current_waits"],
		"innodb_lock_waits_all": status["Innodb_row_lock_waits"],
		"slow_queries_5s":       slowQueries,
		"max_query_sec":         maxQuerySec,
	}
}
