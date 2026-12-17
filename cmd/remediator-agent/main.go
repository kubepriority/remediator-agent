package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	app "github.com/kubepriority/remediator-agent"
	"github.com/kubepriority/remediator-agent/internal/remote"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-version", "version":
			fmt.Println(app.Version())
			return
		case "install":
			if err := installService(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "erro ao instalar servico:", err)
				os.Exit(1)
			}
			return
		case "upgrade":
			if err := upgradeService(); err != nil {
				fmt.Fprintln(os.Stderr, "erro ao atualizar servico:", err)
				os.Exit(1)
			}
			return
		case "uninstall":
			if err := uninstallService(); err != nil {
				fmt.Fprintln(os.Stderr, "erro ao remover servico:", err)
				os.Exit(1)
			}
			return
		}
	}
	if err := runPlatform(); err != nil {
		slog.Error("remediator-agent encerrado com erro", "err", err)
		os.Exit(1)
	}
}

func defaultEnvFile() string {
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\RemediatorAgent\agent.env`
	}
	return "/etc/remediator-agent/agent.env"
}

func loadEnvFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

func runAgentLoop(ctx context.Context) error {
	loadEnvFile(defaultEnvFile())
	confDDir := strings.TrimSpace(os.Getenv("AGENT_CONFD_DIR"))
	if confDDir == "" {
		confDDir = remote.DefaultConfDDir()
	}
	dbInstances, err := remote.LoadConfD(confDDir)
	if err != nil {
		return fmt.Errorf("conf.d (%s): %w", confDDir, err)
	}
	httpClient, err := remote.NewHTTPClient(remote.TLSConfig{
		CAFile:   os.Getenv("AGENT_TLS_CA_FILE"),
		CertFile: os.Getenv("AGENT_TLS_CERT_FILE"),
		KeyFile:  os.Getenv("AGENT_TLS_KEY_FILE"),
	}, 15*time.Second)
	if err != nil {
		return fmt.Errorf("configuracao TLS/mTLS do agente: %w", err)
	}
	ag := &remote.Agent{
		CoordinatorURL: strings.TrimSpace(os.Getenv("COORDINATOR_URL")),
		Token:          strings.TrimSpace(os.Getenv("AGENT_TOKEN")),
		TargetType:     "vm",
		Tenant:         strings.TrimSpace(os.Getenv("AGENT_TENANT")),
		Env:            strings.TrimSpace(os.Getenv("AGENT_ENV")),
		Cluster:        strings.TrimSpace(os.Getenv("AGENT_CLUSTER")),
		Tags:           remote.ParseTags(os.Getenv("AGENT_TAGS")),
		DBInstances:    dbInstances,
		Version:        app.Version(),
		HTTP:           httpClient,
	}
	if raw := strings.TrimSpace(os.Getenv("AGENT_MOUNTS")); raw != "" {
		for _, m := range strings.Split(raw, ",") {
			if m = strings.TrimSpace(m); m != "" {
				ag.AllowedMounts = append(ag.AllowedMounts, m)
			}
		}
	}
	slog.Info("remediator-agent iniciado", "version", ag.Version, "os", runtime.GOOS, "db_instances", len(dbInstances))
	return ag.Run(ctx)
}

func parseInstallFlags(args []string) (url, token, mounts, confd string, forceConfig bool, err error) {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	defaultMount := "/"
	if runtime.GOOS == "windows" {
		defaultMount = `C:\`
	}
	fs.StringVar(&url, "url", "", "URL do Remediator (ex.: https://remediator.kubepriority.com.br)")
	fs.StringVar(&token, "token", "", "Token gerado na console do Remediator")
	fs.StringVar(&mounts, "mounts", defaultMount, "Unidades ou pontos de montagem autorizados")
	fs.StringVar(&confd, "confd", remote.DefaultConfDDir(), "Diretorio conf.d para integracoes YAML")
	fs.BoolVar(&forceConfig, "force-config", false, "Sobrescreve agent.env existente (padrao: preserva arquivos de configuracao)")
	if err = fs.Parse(args); err != nil {
		return
	}
	url = strings.TrimRight(strings.TrimSpace(url), "/")
	token = strings.TrimSpace(token)
	if url == "" || token == "" {
		err = fmt.Errorf("informe --url e --token")
	}
	return
}

func defaultConfDDir() string {
	return remote.DefaultConfDDir()
}

// 2026-12-15: upgrades e reinstalacoes nunca devem sobrescrever arquivos de
// configuracao existentes (agent.env e conf.d/*.yaml), salvo --force-config.
func writeEnvFile(envPath, url, token, mounts, confd string, forceConfig bool) error {
	if err := os.MkdirAll(filepath.Dir(envPath), 0o750); err != nil {
		return err
	}
	if err := os.MkdirAll(confd, 0o750); err != nil {
		return err
	}
	if err := writeConfDExamples(confd); err != nil {
		return err
	}
	if !forceConfig {
		if _, err := os.Stat(envPath); err == nil {
			fmt.Printf("Configuracao existente preservada em %s (nenhum arquivo foi sobrescrito).\n", envPath)
			return nil
		}
	}
	content := fmt.Sprintf("COORDINATOR_URL=%s\nAGENT_TOKEN=%s\nAGENT_TARGET_TYPE=vm\nAGENT_MOUNTS=%s\nAGENT_CONFD_DIR=%s\n",
		url, token, mounts, confd)
	return os.WriteFile(envPath, []byte(content), 0o600)
}

func writeConfDExamples(confd string) error {
	examples := map[string]string{
		"postgres.yaml.example": `# Renomeie para postgres.yaml para ativar (o agente le apenas arquivos *.yaml / *.yml).
# A senha deve vir da variavel de ambiente indicada em password_env (nunca em texto plano no YAML).
instances:
  - name: pedidos-prd
    engine: postgres
    host: 10.0.1.25
    port: 5432
    database: pedidos
    username: remediator_ro
    password_env: DB_PEDIDOS_PASSWORD
    sslmode: require
    read_only: true
`,
		"mysql.yaml.example": `# Renomeie para mysql.yaml para ativar (o agente le apenas arquivos *.yaml / *.yml).
instances:
  - name: catalogo-prd
    engine: mysql
    host: 10.0.1.30
    port: 3306
    database: catalogo
    username: remediator_ro
    password_env: DB_CATALOGO_PASSWORD
    sslmode: preferred
    read_only: true
`,
		"sqlserver.yaml.example": `# Renomeie para sqlserver.yaml para ativar (o agente le apenas arquivos *.yaml / *.yml).
instances:
  - name: erp-prd
    engine: sqlserver
    host: 10.0.1.40
    port: 1433
    database: erp
    username: remediator_ro
    password_env: DB_ERP_PASSWORD
    sslmode: require
    read_only: true
`,
		"mongodb.yaml.example": `# Renomeie para mongodb.yaml para ativar (o agente le apenas arquivos *.yaml / *.yml).
instances:
  - name: eventos-prd
    engine: mongodb
    host: 10.0.1.50
    port: 27017
    database: admin
    username: remediator_ro
    password_env: DB_EVENTOS_PASSWORD
    sslmode: require
    read_only: true
`,
	}
	for name, body := range examples {
		p := filepath.Join(confd, name)
		if _, err := os.Stat(p); err == nil {
			continue
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}
