package remote

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func (a *Agent) executeDB(ctx context.Context, t Task) (bool, map[string]any) {
	if t.Operation == "db_instances" {
		items := make([]map[string]any, 0, len(a.DBInstances))
		for _, inst := range a.DBInstances {
			items = append(items, map[string]any{
				"name":   inst.Name,
				"engine": inst.Engine,
				"host":   inst.Host,
				"port":   inst.Port,
			})
		}
		return true, map[string]any{"total": len(items), "instances": items}
	}
	name, _ := t.Args["instance"].(string)
	name = strings.TrimSpace(name)
	var inst *DBInstance
	for i := range a.DBInstances {
		if a.DBInstances[i].Name == name {
			inst = &a.DBInstances[i]
			break
		}
	}
	if inst == nil {
		return false, map[string]any{"error": "instancia de banco nao encontrada em conf.d"}
	}
	if t.Operation == "db_slow_queries" {
		return querySlowQueries(ctx, *inst)
	}
	switch inst.Engine {
	case "postgres":
		return queryPostgresHealth(ctx, *inst)
	case "mysql":
		return queryMySQLHealth(ctx, *inst)
	case "sqlserver":
		return querySQLServerHealth(ctx, *inst)
	case "mongodb":
		return queryMongoDBHealth(ctx, *inst)
	default:
		return false, map[string]any{"error": fmt.Sprintf("engine %s nao suportada", inst.Engine)}
	}
}

func queryPostgresHealth(ctx context.Context, inst DBInstance) (bool, map[string]any) {
	pass := os.Getenv(inst.PasswordEnv)
	if pass == "" {
		return false, map[string]any{"error": fmt.Sprintf("variavel de ambiente %s nao definida", inst.PasswordEnv)}
	}
	dbName := inst.Database
	if dbName == "" {
		dbName = "postgres"
	}
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(inst.Username, pass),
		Host:   fmt.Sprintf("%s:%d", inst.Host, inst.Port),
		Path:   "/" + dbName,
	}
	q := u.Query()
	q.Set("sslmode", inst.SSLMode)
	q.Set("default_transaction_read_only", "on")
	q.Set("application_name", "remediator-agent-ro")
	u.RawQuery = q.Encode()

	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.Connect(qctx, u.String())
	if err != nil {
		return false, map[string]any{"error": "falha ao conectar no PostgreSQL"}
	}
	defer conn.Close(context.Background())

	var maxConnStr string
	_ = conn.QueryRow(qctx, `SHOW max_connections`).Scan(&maxConnStr)
	maxConn, _ := strconv.Atoi(maxConnStr)

	var totalConn, activeConn, idleTx, waitingLock, slowQueries int
	var maxSlowSec float64
	err = conn.QueryRow(qctx, `
SELECT
  count(*)::int,
  count(*) FILTER (WHERE state = 'active')::int,
  count(*) FILTER (WHERE state = 'idle in transaction')::int,
  count(*) FILTER (WHERE wait_event_type = 'Lock')::int,
  count(*) FILTER (WHERE state = 'active' AND now() - query_start > interval '5 seconds')::int,
  coalesce(max(extract(epoch FROM (now() - query_start))) FILTER (WHERE state = 'active'), 0)::float8
FROM pg_stat_activity
WHERE datname = current_database()`).Scan(&totalConn, &activeConn, &idleTx, &waitingLock, &slowQueries, &maxSlowSec)
	if err != nil {
		return false, map[string]any{"error": "falha ao consultar pg_stat_activity"}
	}

	var deadlocks int64
	_ = conn.QueryRow(qctx, `SELECT coalesce(deadlocks, 0) FROM pg_stat_database WHERE datname = current_database()`).Scan(&deadlocks)

	var inRecovery bool
	_ = conn.QueryRow(qctx, `SELECT pg_is_in_recovery()`).Scan(&inRecovery)

	return true, map[string]any{
		"instance":         inst.Name,
		"engine":           "postgres",
		"database":         dbName,
		"max_connections":  maxConn,
		"connections":      totalConn,
		"active":           activeConn,
		"idle_in_tx":       idleTx,
		"waiting_on_lock":  waitingLock,
		"slow_queries_5s":  slowQueries,
		"max_query_sec":    int(maxSlowSec + 0.5),
		"deadlocks_total":  deadlocks,
		"in_recovery":      inRecovery,
	}
}
