# Remediator Agent

Agente remoto somente leitura multiplataforma (**Linux**, **Windows Server** e **Kubernetes**) para a plataforma [Remediator](https://remediator.kubepriority.com.br) da **Kubepriority**.

## Arquitetura e Seguranca

- **Somente leitura (read-only):** o agente nunca executa comandos de shell arbitrarios e nunca altera recursos do sistema operacional, Kubernetes ou bancos de dados.
- **Conexao de saida autenticada:** inicia comunicacao HTTPS (com suporte opcional a mTLS via `AGENT_TLS_CA_FILE`, `AGENT_TLS_CERT_FILE`, `AGENT_TLS_KEY_FILE`) usando token individual gerado na console.
- **Integracoes DBA (`conf.d/*.yaml`):** suporta inspecao somente leitura de **PostgreSQL**, **MySQL/MariaDB**, **SQL Server** e **MongoDB**. Senhas em texto plano sao bloqueadas; credenciais entram apenas via variavel de ambiente (`password_env`).
- **Upgrade seguro:** o comando `upgrade` atualiza apenas o binario sem sobrescrever `agent.env` nem arquivos existentes em `conf.d/`.

## Instalacao rapida

### Windows Server (PowerShell como Administrador)

```powershell
.\remediator-agent-windows-amd64.exe install `
  --url "https://remediator.kubepriority.com.br" `
  --token "<AGENT_TOKEN>" `
  --mounts "C:\"
```

Atualizacao preservando configuracoes:
```powershell
.\remediator-agent-windows-amd64.exe upgrade
```

### Linux (systemd)

```bash
chmod +x ./remediator-agent-linux-amd64
sudo ./remediator-agent-linux-amd64 install \
  --url "https://remediator.kubepriority.com.br" \
  --token "<AGENT_TOKEN>" \
  --mounts "/,/var"
```

Atualizacao preservando configuracoes:
```bash
sudo ./remediator-agent-linux-amd64 upgrade
```

### Kubernetes (Helm)

```bash
helm upgrade --install remediator-agent ./charts/remediator-agent \
  -n remediator-agent --create-namespace \
  --set agent.coordinatorUrl=https://remediator.kubepriority.com.br \
  --set agent.existingSecret=remediator-agent-token \
  --set 'agent.namespaces={demo}'
```

## Code Signing Policy

Free code signing provided by [SignPath.io](https://signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).

- **Authors and approvers:** Kubepriority maintainers (`kubepriority`).
- **Build reproducibility:** all signed Windows binaries are built exclusively from this public repository via GitHub Actions (`.github/workflows/release.yml`).
- **Privacy:** the agent collects only operational telemetry explicitly configured by the administrator and transmits it only to the configured `COORDINATOR_URL`.

## License

Licensed under the [Apache License 2.0](LICENSE).
