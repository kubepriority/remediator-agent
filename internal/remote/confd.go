package remote

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

var (
	validDBName   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}$`)
	validEnvName  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{1,127}$`)
	validEngines  = map[string]bool{"postgres": true, "mysql": true, "sqlserver": true, "mongodb": true}
	ErrBadConfD   = errors.New("configuracao conf.d invalida")
)

// DBInstance representa uma integracao de banco carregada de conf.d/*.yaml.
// Credenciais nunca ficam no YAML: apenas o nome da variavel de ambiente em PasswordEnv.
type DBInstance struct {
	Name        string `json:"name"`
	Engine      string `json:"engine"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Database    string `json:"database"`
	Username    string `json:"username"`
	Password    string `json:"password,omitempty"` // rejeitado se preenchido em texto plano
	PasswordEnv string `json:"password_env"`
	SSLMode     string `json:"sslmode,omitempty"`
	ReadOnly    *bool  `json:"read_only,omitempty"`
}

type confDFile struct {
	Instances []DBInstance `json:"instances"`
}

// DefaultConfDDir devolve o diretorio padrao conf.d por sistema operacional.
func DefaultConfDDir() string {
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\RemediatorAgent\conf.d`
	}
	return "/etc/remediator-agent/conf.d"
}

// LoadConfD carrega todos os arquivos *.yaml e *.yml do diretorio conf.d.
// Se o diretorio nao existir, devolve lista vazia sem erro (integracoes opcionais).
func LoadConfD(dir string) ([]DBInstance, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".yaml" || ext == ".yml" {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	seen := map[string]bool{}
	var out []DBInstance
	for _, fname := range names {
		raw, err := os.ReadFile(filepath.Join(dir, fname))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fname, err)
		}
		var doc confDFile
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", fname, err)
		}
		for _, inst := range doc.Instances {
			if err := validateDBInstance(&inst); err != nil {
				return nil, fmt.Errorf("%s (%s): %w", fname, inst.Name, err)
			}
			if seen[inst.Name] {
				return nil, fmt.Errorf("%s: instancia duplicada %q: %w", fname, inst.Name, ErrBadConfD)
			}
			seen[inst.Name] = true
			out = append(out, inst)
		}
	}
	return out, nil
}

func validateDBInstance(inst *DBInstance) error {
	inst.Name = strings.TrimSpace(inst.Name)
	inst.Engine = strings.ToLower(strings.TrimSpace(inst.Engine))
	inst.Host = strings.TrimSpace(inst.Host)
	inst.Database = strings.TrimSpace(inst.Database)
	inst.Username = strings.TrimSpace(inst.Username)
	inst.PasswordEnv = strings.TrimSpace(inst.PasswordEnv)
	inst.SSLMode = strings.TrimSpace(inst.SSLMode)

	if !validDBName.MatchString(inst.Name) {
		return fmt.Errorf("nome invalido: %w", ErrBadConfD)
	}
	if !validEngines[inst.Engine] {
		return fmt.Errorf("engine %q nao suportada: %w", inst.Engine, ErrBadConfD)
	}
	if inst.Host == "" || inst.Port < 1 || inst.Port > 65535 || inst.Username == "" {
		return fmt.Errorf("host, port ou username invalidos: %w", ErrBadConfD)
	}
	if strings.TrimSpace(inst.Password) != "" {
		return fmt.Errorf("senha em texto plano proibida no YAML; use password_env: %w", ErrBadConfD)
	}
	if !validEnvName.MatchString(inst.PasswordEnv) {
		return fmt.Errorf("password_env invalido: %w", ErrBadConfD)
	}
	if inst.ReadOnly != nil && !*inst.ReadOnly {
		return fmt.Errorf("somente read_only=true e permitido: %w", ErrBadConfD)
	}
	if inst.SSLMode == "" {
		inst.SSLMode = "require"
	}
	return nil
}
