package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
)

func TestAgentExecuteAndPoll(t *testing.T) {
	kubeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"apiVersion":"v1","kind":"PodList","items":[{"apiVersion":"v1","kind":"Pod","metadata":{"name":"ingress-nginx-controller-1","namespace":"ingress-nginx"},"status":{"phase":"Running","containerStatuses":[{"name":"controller","ready":true,"restartCount":0}]}}]}`))
	}))
	defer kubeSrv.Close()
	kube, err := dynamic.NewForConfig(&rest.Config{Host: kubeSrv.URL})
	if err != nil {
		t.Fatal(err)
	}

	var hbCalls, resultCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ag-token" {
			http.Error(w, "unauthorized", 401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/agent/heartbeat":
			hbCalls.Add(1)
			w.Write([]byte(`{"id":"k8s-ingress-nginx"}`))
		case "/agent/tasks":
			w.Write([]byte(`{"items":[{"id":"t1","operation":"pods_status"}]}`))
		case "/agent/tasks/t1/result":
			var body struct {
				OK     bool           `json:"ok"`
				Result map[string]any `json:"result"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !body.OK || body.Result["total"] != float64(1) {
				t.Fatalf("resultado inesperado: %+v err=%v", body, err)
			}
			resultCalls.Add(1)
			w.Write([]byte(`{"status":"done"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ag := &Agent{CoordinatorURL: srv.URL, Token: "ag-token", Namespace: "ingress-nginx", Version: "3.5.0-alpha.1", Kube: kube}
	if err := ag.Heartbeat(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := ag.PollOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if hbCalls.Load() != 1 || resultCalls.Load() != 1 {
		t.Fatalf("hb=%d result=%d", hbCalls.Load(), resultCalls.Load())
	}

	ok, out := ag.Execute(t.Context(), Task{ID: "t2", Operation: "exec_shell"})
	if ok || out["error"] != "operacao nao permitida" {
		t.Fatalf("operacao arbitraria deveria ser recusada: ok=%v out=%v", ok, out)
	}
}
