package remote

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"time"

	_ "github.com/microsoft/go-mssqldb"
)

func querySQLServerHealth(ctx context.Context, inst DBInstance) (bool, map[string]any) {
	pass := os.Getenv(inst.PasswordEnv)
	if pass == "" {
		return false, map[string]any{"error": fmt.Sprintf("variavel de ambiente %s nao definida", inst.PasswordEnv)}
	}
	u := &url.URL{
		Scheme: "sqlserver",
		User:   url.UserPassword(inst.Username, pass),
		Host:   fmt.Sprintf("%s:%d", inst.Host, inst.Port),
	}
	q := u.Query()
	if inst.Database != "" {
		q.Set("database", inst.Database)
	}
	q.Set("application intent", "ReadOnly")
	q.Set("app name", "remediator-agent-ro")
	q.Set("connection timeout", "5")
	if inst.SSLMode == "disable" {
		q.Set("encrypt", "disable")
	} else {
		q.Set("encrypt", "true")
		q.Set("TrustServerCertificate", "true")
	}
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlserver", u.String())
	if err != nil {
		return false, map[string]any{"error": "falha ao inicializar cliente SQL Server"}
	}
	defer db.Close()

	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(qctx); err != nil {
		return false, map[string]any{"error": "falha ao conectar no SQL Server"}
	}

	var totalSessions, activeRequests, blockedRequests, slowRequests int
	var maxElapsedSec int
	err = db.QueryRowContext(qctx, `
SELECT
  (SELECT count(*) FROM sys.dm_exec_sessions WHERE is_user_process = 1),
  count(*),
  coalesce(sum(CASE WHEN blocking_session_id <> 0 THEN 1 ELSE 0 END), 0),
  coalesce(sum(CASE WHEN total_elapsed_time > 5000 THEN 1 ELSE 0 END), 0),
  coalesce(max(total_elapsed_time) / 1000, 0)
FROM sys.dm_exec_requests
WHERE session_id <> @@SPID`).Scan(&totalSessions, &activeRequests, &blockedRequests, &slowRequests, &maxElapsedSec)
	if err != nil {
		return false, map[string]any{"error": "falha ao consultar DMVs do SQL Server"}
	}

	var deadlocks int64
	_ = db.QueryRowContext(qctx, `SELECT coalesce(cntr_value, 0) FROM sys.dm_os_performance_counters WHERE counter_name = 'Number of Deadlocks/sec' AND instance_name = '_Total'`).Scan(&deadlocks)

	return true, map[string]any{
		"instance":         inst.Name,
		"engine":           "sqlserver",
		"database":         inst.Database,
		"user_sessions":    totalSessions,
		"active_requests":  activeRequests,
		"blocked_requests": blockedRequests,
		"slow_queries_5s":  slowRequests,
		"max_query_sec":    maxElapsedSec,
		"deadlocks_total":  deadlocks,
	}
}
