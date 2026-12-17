package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var (
	podsGVR        = schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	eventsGVR      = schema.GroupVersionResource{Version: "v1", Resource: "events"}
	deploymentsGVR = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
)

type Task struct {
	ID        string         `json:"id"`
	Operation string         `json:"operation"`
	Args      map[string]any `json:"args"`
}

type Agent struct {
	CoordinatorURL    string
	Token             string
	TargetType        string
	Namespace         string
	Tenant            string
	Env               string
	Cluster           string
	Tags              map[string]string
	AllowedMounts     []string
	DBInstances       []DBInstance
	Version           string
	HeartbeatInterval time.Duration
	PollInterval      time.Duration
	HTTP              *http.Client
	Kube              dynamic.Interface
}

// ParseTags converte uma string "chave=valor,equipe=sre" em mapa de tags.
func ParseTags(raw string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		if k == "" {
			continue
		}
		v := ""
		if len(kv) == 2 {
			v = strings.TrimSpace(kv[1])
		}
		out[k] = v
	}
	return out
}

func (a *Agent) client() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func (a *Agent) Run(ctx context.Context) error {
	if a.CoordinatorURL == "" || a.Token == "" {
		return fmt.Errorf("configuracao incompleta do agente remoto")
	}
	if a.TargetType != "vm" && (a.Namespace == "" || a.Kube == nil) {
		return fmt.Errorf("configuracao incompleta do agente kubernetes")
	}
	hbInterval := a.HeartbeatInterval
	if hbInterval <= 0 {
		hbInterval = 30 * time.Second
	}
	pollInterval := a.PollInterval
	if pollInterval <= 0 {
		pollInterval = 10 * time.Second
	}
	if err := a.Heartbeat(ctx); err != nil {
		slog.Warn("Falha no heartbeat inicial do agente.", "err", err)
	}
	hbTick := time.NewTicker(hbInterval)
	pollTick := time.NewTicker(pollInterval)
	defer hbTick.Stop()
	defer pollTick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-hbTick.C:
			if err := a.Heartbeat(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("Falha no heartbeat do agente.", "err", err)
			}
		case <-pollTick.C:
			if err := a.PollOnce(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("Falha ao processar tarefas do agente.", "err", err)
			}
		}
	}
}

func (a *Agent) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return err
		}
	}
	url := strings.TrimRight(a.CoordinatorURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, url, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("status %d em %s", res.StatusCode, path)
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

func (a *Agent) Heartbeat(ctx context.Context) error {
	integrations := make([]map[string]any, 0, len(a.DBInstances))
	for _, db := range a.DBInstances {
		integrations = append(integrations, map[string]any{
			"name":     db.Name,
			"engine":   db.Engine,
			"host":     db.Host,
			"port":     db.Port,
			"database": db.Database,
		})
	}
	payload := map[string]any{
		"version":      a.Version,
		"integrations": integrations,
	}
	if a.Tenant != "" {
		payload["tenant"] = a.Tenant
	}
	if a.Env != "" {
		payload["env"] = a.Env
	}
	if a.Cluster != "" {
		payload["cluster"] = a.Cluster
	}
	if len(a.Tags) > 0 {
		payload["tags"] = a.Tags
	}
	return a.doJSON(ctx, http.MethodPost, "/agent/heartbeat", payload, nil)
}

func (a *Agent) PollOnce(ctx context.Context) error {
	var res struct {
		Items []Task `json:"items"`
	}
	if err := a.doJSON(ctx, http.MethodGet, "/agent/tasks", nil, &res); err != nil {
		return err
	}
	for _, t := range res.Items {
		ok, out := a.Execute(ctx, t)
		if err := a.doJSON(ctx, http.MethodPost, "/agent/tasks/"+t.ID+"/result", map[string]any{"ok": ok, "result": out}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (a *Agent) resolveNamespace(args map[string]any) (string, bool) {
	var allowed []string
	for _, raw := range strings.Split(a.Namespace, ",") {
		if ns := strings.TrimSpace(raw); ns != "" {
			allowed = append(allowed, ns)
		}
	}
	if len(allowed) == 0 {
		return "", false
	}
	req, _ := args["namespace"].(string)
	req = strings.TrimSpace(req)
	if req == "" {
		return allowed[0], true
	}
	for _, ns := range allowed {
		if ns == req {
			return ns, true
		}
	}
	return "", false
}

// Executa apenas consultas tipadas de leitura no escopo autorizado do agente.
func (a *Agent) Execute(ctx context.Context, t Task) (bool, map[string]any) {
	if t.Operation == "db_instances" || t.Operation == "db_health" || t.Operation == "db_slow_queries" {
		return a.executeDB(ctx, t)
	}
	if a.TargetType == "vm" {
		return a.executeVM(t)
	}
	if a.Kube == nil {
		return false, map[string]any{"error": "cliente kubernetes indisponivel"}
	}
	ns, ok := a.resolveNamespace(t.Args)
	if !ok {
		return false, map[string]any{"error": "namespace fora do escopo autorizado do agente"}
	}
	switch t.Operation {
	case "pods_status":
		list, err := a.Kube.Resource(podsGVR).Namespace(ns).List(ctx, metav1.ListOptions{Limit: 50})
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		var readyCount int
		pods := make([]map[string]any, 0, min(len(list.Items), 20))
		for _, item := range list.Items {
			phase, _, _ := unstructured.NestedString(item.Object, "status", "phase")
			statuses, _, _ := unstructured.NestedSlice(item.Object, "status", "containerStatuses")
			ready := len(statuses) > 0
			var restarts int64
			for _, raw := range statuses {
				st, _ := raw.(map[string]any)
				if r, _ := st["ready"].(bool); !r {
					ready = false
				}
				if c, ok := st["restartCount"].(int64); ok {
					restarts += c
				}
			}
			if ready {
				readyCount++
			}
			if len(pods) < 20 {
				pods = append(pods, map[string]any{"name": item.GetName(), "phase": phase, "ready": ready, "restarts": restarts})
			}
		}
		return true, map[string]any{"namespace": ns, "total": len(list.Items), "ready": readyCount, "pods": pods}
	case "deployments_status":
		list, err := a.Kube.Resource(deploymentsGVR).Namespace(ns).List(ctx, metav1.ListOptions{Limit: 50})
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		deps := make([]map[string]any, 0, min(len(list.Items), 20))
		for _, item := range list.Items {
			if len(deps) >= 20 {
				break
			}
			desired, _, _ := unstructured.NestedInt64(item.Object, "spec", "replicas")
			ready, _, _ := unstructured.NestedInt64(item.Object, "status", "readyReplicas")
			avail, _, _ := unstructured.NestedInt64(item.Object, "status", "availableReplicas")
			deps = append(deps, map[string]any{"name": item.GetName(), "replicas": desired, "ready": ready, "available": avail})
		}
		return true, map[string]any{"namespace": ns, "total": len(list.Items), "deployments": deps}
	case "pod_events":
		list, err := a.Kube.Resource(eventsGVR).Namespace(ns).List(ctx, metav1.ListOptions{Limit: 50})
		if err != nil {
			return false, map[string]any{"error": err.Error()}
		}
		events := make([]map[string]any, 0, min(len(list.Items), 20))
		for _, item := range list.Items {
			if len(events) >= 20 {
				break
			}
			reason, _, _ := unstructured.NestedString(item.Object, "reason")
			kind, _, _ := unstructured.NestedString(item.Object, "involvedObject", "kind")
			name, _, _ := unstructured.NestedString(item.Object, "involvedObject", "name")
			count, _, _ := unstructured.NestedInt64(item.Object, "count")
			events = append(events, map[string]any{"reason": reason, "kind": kind, "name": name, "count": count})
		}
		return true, map[string]any{"namespace": ns, "total": len(list.Items), "events": events}
	default:
		return false, map[string]any{"error": "operacao nao permitida"}
	}
}
