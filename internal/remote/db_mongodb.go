package remote

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

func queryMongoDBHealth(ctx context.Context, inst DBInstance) (bool, map[string]any) {
	pass := os.Getenv(inst.PasswordEnv)
	if pass == "" {
		return false, map[string]any{"error": fmt.Sprintf("variavel de ambiente %s nao definida", inst.PasswordEnv)}
	}
	authDB := inst.Database
	if authDB == "" {
		authDB = "admin"
	}
	u := &url.URL{
		Scheme: "mongodb",
		User:   url.UserPassword(inst.Username, pass),
		Host:   fmt.Sprintf("%s:%d", inst.Host, inst.Port),
		Path:   "/" + authDB,
	}
	q := u.Query()
	q.Set("appName", "remediator-agent-ro")
	if inst.SSLMode != "disable" && inst.SSLMode != "false" {
		q.Set("tls", "true")
	}
	u.RawQuery = q.Encode()

	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client, err := mongo.Connect(options.Client().ApplyURI(u.String()).SetReadPreference(readpref.SecondaryPreferred()))
	if err != nil {
		return false, map[string]any{"error": "falha ao inicializar cliente MongoDB"}
	}
	defer client.Disconnect(context.Background())

	if err := client.Ping(qctx, readpref.SecondaryPreferred()); err != nil {
		return false, map[string]any{"error": "falha ao conectar no MongoDB"}
	}

	var status struct {
		Connections struct {
			Current   int64 `bson:"current"`
			Available int64 `bson:"available"`
		} `bson:"connections"`
		WiredTiger struct {
			Cache struct {
				BytesInCache int64 `bson:"bytes currently in the cache"`
				MaxBytes     int64 `bson:"maximum bytes configured"`
				DirtyBytes   int64 `bson:"tracked dirty bytes in the cache"`
			} `bson:"cache"`
		} `bson:"wiredTiger"`
		Repl struct {
			SetName    string `bson:"setName"`
			IsWritable bool   `bson:"isWritablePrimary"`
			Primary    string `bson:"primary"`
		} `bson:"repl"`
	}
	if err := client.Database("admin").RunCommand(qctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&status); err != nil {
		return false, map[string]any{"error": "falha ao executar serverStatus no MongoDB"}
	}

	var cachePct int
	if status.WiredTiger.Cache.MaxBytes > 0 {
		cachePct = int(float64(status.WiredTiger.Cache.BytesInCache)*100/float64(status.WiredTiger.Cache.MaxBytes) + 0.5)
	}

	return true, map[string]any{
		"instance":              inst.Name,
		"engine":                "mongodb",
		"connections_current":   status.Connections.Current,
		"connections_available": status.Connections.Available,
		"wt_cache_used_pct":     cachePct,
		"wt_cache_dirty_mb":     status.WiredTiger.Cache.DirtyBytes / (1024 * 1024),
		"replica_set":           status.Repl.SetName,
		"is_primary":            status.Repl.IsWritable,
		"primary":               status.Repl.Primary,
	}
}
