package remote

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfDValidAndGuards(t *testing.T) {
	dir := t.TempDir()
	validYAML := `instances:
  - name: pedidos-prd
    engine: postgres
    host: 10.0.1.25
    port: 5432
    database: pedidos
    username: remediator_ro
    password_env: DB_PEDIDOS_PASSWORD
    sslmode: require
    read_only: true
`
	if err := os.WriteFile(filepath.Join(dir, "postgres.yaml"), []byte(validYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := LoadConfD(dir)
	if err != nil {
		t.Fatalf("esperava conf.d valido, erro: %v", err)
	}
	if len(list) != 1 || list[0].Name != "pedidos-prd" || list[0].Engine != "postgres" {
		t.Fatalf("instancia inesperada: %+v", list)
	}

	// Rejeitar senha em texto plano no YAML.
	badPassDir := t.TempDir()
	badPass := `instances:
  - name: db-bad
    engine: postgres
    host: 127.0.0.1
    port: 5432
    username: ro
    password: secret
    password_env: DB_PASS
`
	_ = os.WriteFile(filepath.Join(badPassDir, "bad.yaml"), []byte(badPass), 0o600)
	if _, err := LoadConfD(badPassDir); !errors.Is(err, ErrBadConfD) {
		t.Fatalf("esperava ErrBadConfD para senha em texto plano, obteve: %v", err)
	}

	// Rejeitar read_only: false.
	badRODir := t.TempDir()
	badRO := `instances:
  - name: db-rw
    engine: postgres
    host: 127.0.0.1
    port: 5432
    username: rw
    password_env: DB_PASS
    read_only: false
`
	_ = os.WriteFile(filepath.Join(badRODir, "ro.yaml"), []byte(badRO), 0o600)
	if _, err := LoadConfD(badRODir); !errors.Is(err, ErrBadConfD) {
		t.Fatalf("esperava ErrBadConfD para read_only=false, obteve: %v", err)
	}

	// Diretorio ausente nao deve falhar.
	empty, err := LoadConfD(filepath.Join(dir, "inexistente"))
	if err != nil || len(empty) != 0 {
		t.Fatalf("diretorio ausente deveria retornar vazio sem erro: %v %+v", err, empty)
	}
}

func TestExecuteDBInstancesAndMissing(t *testing.T) {
	ag := &Agent{
		TargetType: "vm",
		DBInstances: []DBInstance{
			{Name: "pedidos-prd", Engine: "postgres", Host: "10.0.1.25", Port: 5432},
		},
	}
	ok, out := ag.Execute(t.Context(), Task{ID: "d1", Operation: "db_instances"})
	if !ok || out["total"] != 1 {
		t.Fatalf("db_instances falhou: ok=%v out=%+v", ok, out)
	}
	ok, out = ag.Execute(t.Context(), Task{ID: "d2", Operation: "db_health", Args: map[string]any{"instance": "outra"}})
	if ok {
		t.Fatalf("esperava falha para instancia inexistente: %+v", out)
	}
}
