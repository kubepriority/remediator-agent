package remote

import "testing"

func TestAgentVMOperations(t *testing.T) {
	ag := &Agent{TargetType: "vm", AllowedMounts: []string{"/"}}

	ok, out := ag.Execute(t.Context(), Task{ID: "v1", Operation: "vm_disk", Args: map[string]any{"mount": "/"}})
	if !ok || out["mount"] != "/" {
		t.Fatalf("vm_disk falhou: ok=%v out=%v", ok, out)
	}
	ok, out = ag.Execute(t.Context(), Task{ID: "v2", Operation: "vm_disk", Args: map[string]any{"mount": "/etc"}})
	if ok || out["error"] != "ponto de montagem fora da lista autorizada" {
		t.Fatalf("mount fora da whitelist deveria ser recusado: ok=%v out=%v", ok, out)
	}
	ok, out = ag.Execute(t.Context(), Task{ID: "v3", Operation: "vm_memory"})
	if !ok || out["total_mb"] == nil {
		t.Fatalf("vm_memory falhou: ok=%v out=%v", ok, out)
	}
	ok, out = ag.Execute(t.Context(), Task{ID: "v4", Operation: "vm_load"})
	if !ok || out["load1"] == nil {
		t.Fatalf("vm_load falhou: ok=%v out=%v", ok, out)
	}
	ok, out = ag.Execute(t.Context(), Task{ID: "v5", Operation: "exec_shell"})
	if ok || out["error"] != "operacao nao permitida" {
		t.Fatalf("operacao arbitraria deveria ser recusada: ok=%v out=%v", ok, out)
	}
}
