//go:build windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "RemediatorAgent"

type winService struct{}

func (w *winService) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	s <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runAgentLoop(ctx) }()
	s <- svc.Status{State: svc.Running, Accepts: accepted}

	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case <-done:
				case <-time.After(8 * time.Second):
				}
				return false, 0
			}
		case <-done:
			s <- svc.Status{State: svc.StopPending}
			return false, 0
		}
	}
}

func runPlatform() error {
	isSvc, err := svc.IsWindowsService()
	if err == nil && isSvc {
		return svc.Run(serviceName, &winService{})
	}
	return runAgentLoop(context.Background())
}

func copySelf(dst string) error {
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
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func installService(args []string) error {
	url, token, mounts, confd, forceConfig, err := parseInstallFlags(args)
	if err != nil {
		return err
	}
	exeDst := `C:\Program Files\RemediatorAgent\remediator-agent.exe`
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("conectar ao Windows Service Manager (execute como Administrador): %w", err)
	}
	defer m.Disconnect()

	if existing, err := m.OpenService(serviceName); err == nil {
		_, _ = existing.Control(svc.Stop)
		_ = existing.Delete()
		existing.Close()
		time.Sleep(2 * time.Second)
	}
	if err := copySelf(exeDst); err != nil {
		return fmt.Errorf("copiar binario para %s: %w", exeDst, err)
	}
	if err := writeEnvFile(defaultEnvFile(), url, token, mounts, confd, forceConfig); err != nil {
		return fmt.Errorf("gravar configuracao: %w", err)
	}
	s, err := m.CreateService(serviceName, exeDst, mgr.Config{
		DisplayName: "Remediator Agent",
		Description: "Agente remoto somente leitura do Remediator (VM e bancos conf.d)",
		StartType:   mgr.StartAutomatic,
	})
	if err != nil {
		return fmt.Errorf("criar servico %s: %w", serviceName, err)
	}
	defer s.Close()
	if err := s.Start(); err != nil {
		return fmt.Errorf("iniciar servico %s: %w", serviceName, err)
	}
	fmt.Printf("Servico %s instalado e iniciado com sucesso.\nConfig: %s\nConf.d: %s\n", serviceName, defaultEnvFile(), confd)
	return nil
}

// upgradeService atualiza apenas o binario do servico Windows preservando
// integralmente agent.env e os arquivos existentes na pasta conf.d.
func upgradeService() error {
	exeDst := `C:\Program Files\RemediatorAgent\remediator-agent.exe`
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("conectar ao Windows Service Manager (execute como Administrador): %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("servico %s nao encontrado (use install na primeira instalacao): %w", serviceName, err)
	}
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	time.Sleep(2 * time.Second)
	if err := copySelf(exeDst); err != nil {
		return fmt.Errorf("atualizar binario em %s: %w", exeDst, err)
	}
	if err := os.MkdirAll(defaultConfDDir(), 0o750); err == nil {
		_ = writeConfDExamples(defaultConfDDir())
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("reiniciar servico %s: %w", serviceName, err)
	}
	fmt.Printf("Servico %s atualizado com sucesso. Configuracoes existentes preservadas em %s.\n", serviceName, defaultEnvFile())
	return nil
}

func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("conectar ao Windows Service Manager (execute como Administrador): %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("servico %s nao encontrado: %w", serviceName, err)
	}
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	if err := s.Delete(); err != nil {
		return err
	}
	fmt.Printf("Servico %s removido com sucesso.\n", serviceName)
	return nil
}
