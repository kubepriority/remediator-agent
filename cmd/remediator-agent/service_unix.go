//go:build !windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
)

const (
	unixBinaryPath  = "/usr/local/bin/remediator-agent"
	systemdUnitPath = "/etc/systemd/system/remediator-agent.service"
	systemdUnitName = "remediator-agent"
)

const systemdUnitTemplate = `[Unit]
Description=Remediator Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=/etc/remediator-agent/agent.env
ExecStart=/usr/local/bin/remediator-agent
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
`

func runPlatform() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runAgentLoop(ctx)
}

func copySelfUnix(dst string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func runSystemctl(args ...string) error {
	cmd := exec.Command("systemctl", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func installService(args []string) error {
	url, token, mounts, confd, forceConfig, err := parseInstallFlags(args)
	if err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("execute como root (sudo) para instalar o servico systemd")
	}
	_ = exec.Command("systemctl", "stop", systemdUnitName).Run()
	if err := copySelfUnix(unixBinaryPath); err != nil {
		return fmt.Errorf("copiar binario para %s: %w", unixBinaryPath, err)
	}
	if err := writeEnvFile(defaultEnvFile(), url, token, mounts, confd, forceConfig); err != nil {
		return fmt.Errorf("gravar configuracao: %w", err)
	}
	if err := os.WriteFile(systemdUnitPath, []byte(systemdUnitTemplate), 0o644); err != nil {
		return fmt.Errorf("gravar unit systemd em %s: %w", systemdUnitPath, err)
	}
	if err := runSystemctl("daemon-reload"); err != nil {
		return fmt.Errorf("systemctl daemon-reload: %w", err)
	}
	if err := runSystemctl("enable", "--now", systemdUnitName); err != nil {
		return fmt.Errorf("systemctl enable --now %s: %w", systemdUnitName, err)
	}
	fmt.Printf("Servico %s instalado e iniciado com sucesso.\nBinario: %s\nConfig: %s\nConf.d: %s\n", systemdUnitName, unixBinaryPath, defaultEnvFile(), confd)
	return nil
}

// upgradeService atualiza apenas o binario Linux preservando integralmente
// /etc/remediator-agent/agent.env e os arquivos existentes em conf.d/.
func upgradeService() error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("execute como root (sudo) para atualizar o servico systemd")
	}
	_ = exec.Command("systemctl", "stop", systemdUnitName).Run()
	if err := copySelfUnix(unixBinaryPath); err != nil {
		return fmt.Errorf("atualizar binario em %s: %w", unixBinaryPath, err)
	}
	if err := os.MkdirAll(defaultConfDDir(), 0o750); err == nil {
		_ = writeConfDExamples(defaultConfDDir())
	}
	if err := runSystemctl("start", systemdUnitName); err != nil {
		return fmt.Errorf("systemctl start %s: %w", systemdUnitName, err)
	}
	fmt.Printf("Servico %s atualizado com sucesso. Configuracoes existentes preservadas em %s.\n", systemdUnitName, defaultEnvFile())
	return nil
}

func uninstallService() error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("execute como root (sudo) para remover o servico systemd")
	}
	_ = exec.Command("systemctl", "disable", "--now", systemdUnitName).Run()
	_ = os.Remove(systemdUnitPath)
	_ = os.Remove(unixBinaryPath)
	_ = runSystemctl("daemon-reload")
	fmt.Printf("Servico %s removido. Arquivos de configuracao em %s foram preservados.\n", systemdUnitName, filepath.Dir(defaultEnvFile()))
	return nil
}
