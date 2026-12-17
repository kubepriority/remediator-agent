package remote

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func truncSQL(q string) string {
	q = strings.Join(strings.Fields(strings.TrimSpace(q)), " ")
	if len(q) > 200 {
		return q[:200] + "..."
	}
	return q
}

// querySlowQueries coleta somente leitura as top 5 queries ativas mais lentas
// nas 4 engines suportadas (PostgreSQL, MySQL, SQL Server e MongoDB).
func querySlowQueries(ctx context.Context, inst DBInstance) (bool, map[string]any) {
	pass := os.Getenv(inst.PasswordEnv)
	if pass == "" {
		return false, map[string]any{"error": fmt.Sprintf("variavel de ambiente %s nao definida", inst.PasswordEnv)}
	}
	qctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	switch inst.Engine {
	case "postgres":
		ssl := inst.SSLMode
		if ssl == "" {
			ssl = "require"
		}
		dsn := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=%s&connect_timeout=5",
			url.QueryEscape(inst.Username), url.QueryEscape(pass), inst.Host, inst.Port, url.PathEscape(inst.Database), url.QueryEscape(ssl))
		conn, err := pgx.Connect(qctx, dsn)
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		defer conn.Close(qctx)
		rows, err := conn.Query(qctx, `
SELECT pid, coalesce(usename,''), coalesce(state,''),
  round(extract(epoch from (now() - query_start))::numeric, 2) AS duration_s,
  coalesce(wait_event_type,''), coalesce(query,'')
FROM pg_stat_activity
WHERE state <> 'idle' AND pid <> pg_backend_pid() AND query_start IS NOT NULL
ORDER BY duration_s DESC
LIMIT 5`)
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var pid int
			var user, state, waitType, query string
			var dur float64
			if rows.Scan(&pid, &user, &state, &dur, &waitType, &query) == nil {
				items = append(items, map[string]any{
					"pid": pid, "user": user, "state": state, "duration_s": dur, "wait": waitType, "query": truncSQL(query),
				})
			}
		}
		return true, map[string]any{"instance": inst.Name, "engine": "postgres", "count": len(items), "queries": items}

	case "mysql":
		tlsMode := "preferred"
		if strings.EqualFold(inst.SSLMode, "disable") {
			tlsMode = "false"
		} else if strings.EqualFold(inst.SSLMode, "require") {
			tlsMode = "skip-verify"
		}
		dsn := fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?timeout=5s&readTimeout=5s&tls=%s",
			inst.Username, pass, inst.Host, inst.Port, inst.Database, tlsMode)
		db, err := sql.Open("mysql", dsn)
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		defer db.Close()
		rows, err := db.QueryContext(qctx, `
SELECT ID, COALESCE(USER,''), COALESCE(STATE,''), COALESCE(TIME,0), COALESCE(INFO,'')
FROM information_schema.PROCESSLIST
WHERE COMMAND <> 'Sleep' AND INFO IS NOT NULL
ORDER BY TIME DESC
LIMIT 5`)
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var id, dur int
			var user, state, info string
			if rows.Scan(&id, &user, &state, &dur, &info) == nil {
				items = append(items, map[string]any{
					"pid": id, "user": user, "state": state, "duration_s": dur, "query": truncSQL(info),
				})
			}
		}
		return true, map[string]any{"instance": inst.Name, "engine": "mysql", "count": len(items), "queries": items}

	case "sqlserver":
		u := &url.URL{
			Scheme: "sqlserver",
			User:   url.UserPassword(inst.Username, pass),
			Host:   fmt.Sprintf("%s:%d", inst.Host, inst.Port),
		}
		q := url.Values{}
		if inst.Database != "" {
			q.Set("database", inst.Database)
		}
		q.Set("connection timeout", "5")
		u.RawQuery = q.Encode()
		db, err := sql.Open("sqlserver", u.String())
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		defer db.Close()
		rows, err := db.QueryContext(qctx, `
SELECT TOP 5 r.session_id, COALESCE(r.status,''), r.total_elapsed_time / 1000.0, COALESCE(r.wait_type,''), COALESCE(t.text,'')
FROM sys.dm_exec_requests r
CROSS APPLY sys.dm_exec_sql_text(r.sql_handle) t
WHERE r.session_id <> @@SPID
ORDER BY r.total_elapsed_time DESC`)
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		defer rows.Close()
		items := []map[string]any{}
		for rows.Next() {
			var sid int
			var st, wt, txt string
			var dur float64
			if rows.Scan(&sid, &st, &dur, &wt, &txt) == nil {
				items = append(items, map[string]any{
					"pid": sid, "state": st, "duration_s": dur, "wait": wt, "query": truncSQL(txt),
				})
			}
		}
		return true, map[string]any{"instance": inst.Name, "engine": "sqlserver", "count": len(items), "queries": items}

	case "mongodb":
		u := &url.URL{
			Scheme: "mongodb",
			User:   url.UserPassword(inst.Username, pass),
			Host:   fmt.Sprintf("%s:%d", inst.Host, inst.Port),
			Path:   "/" + inst.Database,
		}
		client, err := mongo.Connect(options.Client().ApplyURI(u.String()).SetConnectTimeout(5 * time.Second))
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		defer client.Disconnect(context.Background())
		var res bson.M
		if err := client.Database("admin").RunCommand(qctx, bson.D{{Key: "currentOp", Value: true}, {Key: "active", Value: true}}).Decode(&res); err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		items := []map[string]any{}
		if inprog, ok := res["inprog"].(bson.A); ok {
			for _, raw := range inprog {
				if len(items) >= 5 {
					break
				}
				op, _ := raw.(bson.M)
				items = append(items, map[string]any{
					"op": op["op"], "ns": op["ns"], "duration_s": op["secs_running"],
				})
			}
		}
		return true, map[string]any{"instance": inst.Name, "engine": "mongodb", "count": len(items), "queries": items}

	default:
		return false, map[string]any{"error": fmt.Sprintf("engine %s nao suportada", inst.Engine)}
	}
}
